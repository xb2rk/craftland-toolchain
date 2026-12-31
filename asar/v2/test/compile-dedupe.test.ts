import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { join } from "node:path";
import { test } from "node:test";

// eslint-disable-next-line @typescript-eslint/no-require-imports
const compileDedupe = require("../runtime/modules/compile-dedupe.js") as (
  api: Record<string, unknown>,
) => void;

const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));

function makeHost(delayMs = 30) {
  const state = {
    calls: 0,
    genCalls: 0,
    failNext: false,
    lastArgs: null as unknown[] | null,
  };
  class Host {
    editorGenPath = "/nonexistent-editor-gen";
    compiledOutputPath = "/nonexistent-out";
    async GenerateEditorLib(): Promise<string> {
      state.genCalls++;
      return "regen-ok";
    }
    async CallCompiler(...args: unknown[]): Promise<unknown> {
      state.calls++;
      state.lastArgs = args;
      await delay(delayMs);
      if (state.failNext) {
        state.failNext = false;
        return new Error("spawn failed");
      }
      return null;
    }
  }
  return { Host, state };
}

async function install(
  Host: new () => { CallCompiler: (...a: unknown[]) => Promise<unknown> },
  keyFn: (() => string) | null,
  extra?: { logs?: string[]; fs?: Record<string, unknown> },
): Promise<void> {
  const marked = new Set<string>();
  compileDedupe({
    ctx: "renderer",
    fs: extra?.fs ?? {
      appendFileSync: () => undefined,
      readFileSync: () => "",
      statSync: () => null,
    },
    path: require("node:path") as typeof import("node:path"),
    has: (id: string) => marked.has(id),
    mark: (id: string) => marked.add(id),
    log: (_mod: string, msg: string) => extra?.logs?.push(msg),
    manifest: {
      modules: [
        {
          id: "compile-dedupe",
          options: {
            hostModuleId: 87188,
            keyFn: keyFn ?? undefined,
            heartbeatMs: 0,
            whenTimeoutMs: 5,
          },
        },
      ],
    },
    requireModule: (id: number) => {
      if (id !== 87188) throw new Error("bad id");
      return { Host };
    },
    whenModule: () => false,
  });
  // The module installs via its 500ms retry loop (exports scan); wait until
  // the prototype wrapper is actually in place before exercising it.
  const deadline = Date.now() + 5000;
  while (Date.now() < deadline) {
    if ((Host.prototype.CallCompiler as { __patchmodDedupe?: boolean }).__patchmodDedupe) return;
    await delay(25);
  }
  throw new Error("compile-dedupe did not install in time");
}

test("queued compile cancelled by regen epoch reschedules instead of returning Error", async () => {
  let currentKey = "k1";
  const { Host, state } = makeHost(40);
  await install(Host, () => currentKey);
  const h = new Host();

  // First compile occupies the tail chain.
  const first = h.CallCompiler();
  // Second compile (e.g. Run pressed right after a UI save) queues behind it
  // with a new content key.
  currentKey = "k2";
  const second = h.CallCompiler();
  // A regen lands while the second is queued: epoch bumps.
  await delay(5);
  await h.GenerateEditorLib();

  const [r1, r2] = await Promise.all([first, second]);
  assert.equal(r1, null);
  assert.equal(r2, null, "queued Run compile must not fail with cancelled-while-queued");
  assert.ok(state.calls >= 2, `expected a real spawn for the queued call, calls=${state.calls}`);
});

test("queued compile dropped only on genuine CancelCompile while queued", async () => {
  let currentKey = "k1";
  const { Host, state } = makeHost(40);
  // Host needs a CancelCompile for the dedupe wrapper to observe cancels.
  (Host.prototype as { CancelCompile?: unknown }).CancelCompile = function (this: unknown) {
    return undefined;
  };
  await install(Host, () => currentKey);
  const h = new Host() as InstanceType<typeof Host> & { CancelCompile: () => void };

  const first = h.CallCompiler();
  currentKey = "k2";
  const second = h.CallCompiler();
  await delay(5);
  h.CancelCompile();

  assert.equal(await first, null);
  const r2 = await second;
  assert.ok(r2 instanceof Error, `expected cancellation Error, got ${String(r2)}`);
  assert.equal(state.calls, 1);
});

test("spawn env carries derived FCC_COMPILE_PURPOSE and preserves caller env", async () => {
  const { Host, state } = makeHost(1);
  await install(Host, () => "purpose-key");
  const h = new Host();

  await h.CallCompiler("exe", ["-g"], {
    cwd: "/proj",
    env: { FCC_BUILD_KIND: "editor", CUSTOM: "x" },
  });
  let env = (state.lastArgs![2] as { env: Record<string, string> }).env;
  assert.equal(env.FCC_COMPILE_PURPOSE, "editor");
  assert.equal(env.CUSTOM, "x");
  assert.equal(env.FCC_BUILD_KIND, "editor");

  await h.CallCompiler("exe", ["-g"], { cwd: "/proj", env: { FCC_BUILD_KIND: "preview" } });
  env = (state.lastArgs![2] as { env: Record<string, string> }).env;
  assert.equal(env.FCC_COMPILE_PURPOSE, "preview");

  // An explicit purpose from the caller wins over derivation.
  await h.CallCompiler("exe", ["-g"], {
    cwd: "/proj",
    env: { FCC_BUILD_KIND: "preview", FCC_COMPILE_PURPOSE: "run" },
  });
  env = (state.lastArgs![2] as { env: Record<string, string> }).env;
  assert.equal(env.FCC_COMPILE_PURPOSE, "run");
});

test("spawn env carries minted/preserved FCC_TRACE_ID and FCC_EDITORGEN_DIGEST (11.5 pairing)", async () => {
  const savedTrace = process.env.FCC_TRACE_ID;
  const savedDigest = process.env.FCC_EDITORGEN_DIGEST;
  delete process.env.FCC_TRACE_ID;
  delete process.env.FCC_EDITORGEN_DIGEST;
  try {
    const { Host, state } = makeHost(1);
    await install(Host, () => "pairing-key");
    const h = new Host();

    await h.CallCompiler("exe", ["-g"], {
      cwd: "/proj",
      env: { FCC_BUILD_KIND: "preview" },
    });
    let env = (state.lastArgs![2] as { env: Record<string, string> }).env;
    assert.match(
      env.FCC_TRACE_ID ?? "",
      /^fc-[a-z0-9][a-z0-9-]*$/,
      "trace must be minted when caller provides none",
    );
    // Harness fs returns "" for every read, so the normalized symbol
    // digest is the SHA-256 of the empty string.
    assert.equal(
      env.FCC_EDITORGEN_DIGEST,
      createHash("sha256").update("").digest("hex"),
      "editor digest must be the normalized-symbol SHA-256 from the key part",
    );

    // Caller-provided pairing values win over derivation.
    await h.CallCompiler("exe", ["-g"], {
      cwd: "/proj",
      env: {
        FCC_BUILD_KIND: "preview",
        FCC_TRACE_ID: "given-1",
        FCC_EDITORGEN_DIGEST: "given-digest",
      },
    });
    env = (state.lastArgs![2] as { env: Record<string, string> }).env;
    assert.equal(env.FCC_TRACE_ID, "given-1");
    assert.equal(env.FCC_EDITORGEN_DIGEST, "given-digest");

    // -c invocations keep the publish-route convention: no minted trace.
    await h.CallCompiler("exe", ["-c"], { cwd: "/proj", env: { FCC_BUILD_KIND: "preview" } });
    env = (state.lastArgs![2] as { env: Record<string, string> }).env;
    assert.equal(env.FCC_TRACE_ID, undefined);
  } finally {
    if (savedTrace !== undefined) process.env.FCC_TRACE_ID = savedTrace;
    if (savedDigest !== undefined) process.env.FCC_EDITORGEN_DIGEST = savedDigest;
  }
});

test("spawn log carries per-part key summary (11.5 pairing)", async () => {
  const logs: string[] = [];
  const symJson = '{"NameSpace":{"Name":"QUJD"},"FileSpaces":[]}';
  const { Host } = makeHost(1);
  await install(Host, null, {
    logs,
    fs: {
      appendFileSync: () => undefined,
      readFileSync: (p: string) => {
        if (String(p).endsWith("EditorGenSymbol.json")) return symJson;
        throw new Error("missing");
      },
      statSync: () => null,
      readdirSync: () => [],
    },
  });
  const h = new Host();
  await h.CallCompiler("", ["-g"], { cwd: "/proj", env: { FCC_BUILD_KIND: "preview" } });
  const spawn = logs.find((l) => l.startsWith("spawn "));
  assert.ok(spawn, `expected a spawn log line, got: ${logs.join(" | ")}`);
  const expectedEditor = createHash("sha256").update(symJson).digest("hex").slice(0, 12);
  assert.ok(
    spawn!.includes(`editor=${expectedEditor}`),
    `spawn log must carry editor digest prefix: ${spawn}`,
  );
  assert.ok(spawn!.includes("trace=fc-"), `spawn log must carry the trace id: ${spawn}`);
  assert.ok(spawn!.includes("genSymbolNorm="), `spawn log must carry per-part summary: ${spawn}`);
  assert.ok(spawn!.includes("fcconfig=missing"), `spawn log must carry fcconfig part: ${spawn}`);
});

test("queued spawn refreshes editor digest after symbol change (11.5 audit)", async () => {
  const { mkdtempSync, writeFileSync, readFileSync } =
    require("node:fs") as typeof import("node:fs");
  const { tmpdir } = require("node:os") as typeof import("node:os");
  const dir = mkdtempSync(join(tmpdir(), "fc11-digest-"));
  const symPath = join(dir, "EditorGenSymbol.json");
  const v1 = '{"NameSpace":{"Name":"QUJD"},"FileSpaces":[],"v":1}';
  const v2 = '{"NameSpace":{"Name":"QUJD"},"FileSpaces":[],"v":2}';
  writeFileSync(symPath, v1);
  const logs: string[] = [];
  const { Host, state } = makeHost(60);
  await install(Host, null, {
    logs,
    fs: {
      appendFileSync: () => undefined,
      readFileSync: (p: string, enc?: string) => readFileSync(p, enc as BufferEncoding),
      statSync: () => null,
      readdirSync: () => [],
    },
  });
  const h = new Host() as InstanceType<typeof Host> & { editorGenPath: string };
  h.editorGenPath = dir;

  const first = h.CallCompiler("exe", ["-g"], { cwd: "/proj", env: { FCC_BUILD_KIND: "preview" } });
  const second = h.CallCompiler("exe", ["-g"], {
    cwd: "/proj",
    env: { FCC_BUILD_KIND: "preview" },
  });
  await delay(15);
  // Simulate a regen completing while the second call is queued: the
  // symbol on disk changes before its spawn.
  writeFileSync(symPath, v2);
  await Promise.all([first, second]);

  const env = (state.lastArgs![2] as { env: Record<string, string> }).env;
  const want = createHash("sha256").update(v2).digest("hex");
  assert.equal(
    env.FCC_EDITORGEN_DIGEST,
    want,
    "spawn env digest must reflect the symbol at spawn time, not enqueue time",
  );
  const spawnLines = logs.filter((l) => l.startsWith("spawn "));
  const last = spawnLines[spawnLines.length - 1];
  assert.ok(
    last!.includes(`editor=${want.slice(0, 12)}`),
    `spawn log editor= must match env digest: ${last}`,
  );
});

test("concurrent identical compiles still coalesce to one spawn", async () => {
  const { Host, state } = makeHost(20);
  await install(Host, () => "same");
  const h = new Host();
  const rs = await Promise.all([h.CallCompiler(), h.CallCompiler(), h.CallCompiler()]);
  assert.deepEqual(rs, [null, null, null]);
  assert.equal(state.calls, 1);
});

test("memo hit after successful compile is logged and does not respawn", async () => {
  const logs: string[] = [];
  const { Host, state } = makeHost(1);
  await install(Host, () => "memo-key", {
    logs,
    fs: {
      appendFileSync: () => undefined,
      readFileSync: () => "",
      statSync: () => ({ isFile: () => true, size: 1 }),
      readdirSync: () => [],
    },
  });
  const h = new Host();
  const mkArgs = () =>
    ["exe", ["-g"], { cwd: "/proj", env: { FCC_BUILD_KIND: "preview" } }] as unknown[];
  assert.equal(await h.CallCompiler(...mkArgs()), null);
  assert.equal(state.calls, 1);
  assert.equal(await h.CallCompiler(...mkArgs()), null);
  assert.equal(state.calls, 1, "second identical call must memo-hit, not respawn");
  assert.ok(
    logs.some((l) => l.startsWith("memo-hit")),
    `expected memo-hit log: ${logs.join(" | ")}`,
  );
});

test("concurrent identical compiles coalesce and log it", async () => {
  const logs: string[] = [];
  const { Host, state } = makeHost(30);
  await install(Host, () => "coalesce-key", { logs });
  const h = new Host();
  const rs = await Promise.all([h.CallCompiler(), h.CallCompiler()]);
  assert.deepEqual(rs, [null, null]);
  assert.equal(state.calls, 1);
  assert.ok(
    logs.some((l) => l.startsWith("coalesce")),
    `expected coalesce log: ${logs.join(" | ")}`,
  );
});

test("strict phase310 preview bypasses dedupe for any project", async () => {
  const logs: string[] = [];
  const { Host, state } = makeHost(1);
  await install(Host, () => "strict-key", {
    logs,
    fs: {
      appendFileSync: () => undefined,
      readFileSync: () => "",
      statSync: () => ({ isFile: () => true, size: 1 }),
      readdirSync: () => [],
    },
  });
  const h = new Host();
  const mkArgs = () =>
    [
      "exe",
      ["-g"],
      {
        cwd: "/proj/SomeOtherProject",
        env: { FCC_BUILD_KIND: "preview", FCC_PHASE310_ONLY: "1" },
      },
    ] as unknown[];
  assert.equal(await h.CallCompiler(...mkArgs()), null);
  assert.equal(await h.CallCompiler(...mkArgs()), null);
  assert.equal(state.calls, 2, "strict preview must bypass memoize for every project");
  assert.ok(
    logs.filter((l) => l.startsWith("bypass")).length >= 2,
    `expected bypass logs: ${logs.join(" | ")}`,
  );
});
