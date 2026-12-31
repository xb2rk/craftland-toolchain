import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

// eslint-disable-next-line @typescript-eslint/no-require-imports
const gifPrepareTrial = require("../runtime/modules/gif-prepare-trial.js") as (
  api: Record<string, unknown>,
) => void;
// eslint-disable-next-line @typescript-eslint/no-require-imports
const realFs = require("node:fs") as typeof import("node:fs");
// eslint-disable-next-line @typescript-eslint/no-require-imports
const realPath = require("node:path") as typeof import("node:path");

function makeCase(spec: {
  sentinel?: boolean;
  writeSource?: boolean;
  sourceContent?: string;
  gifNewer?: boolean;
  enabledViaOpts?: boolean;
  atlasUuid?: string;
  origFastResult?: unknown;
}) {
  const root = mkdtempSync(join(tmpdir(), "fc-gif-trial-"));
  const modsDir = join(root, "mods");
  mkdirSync(modsDir, { recursive: true });
  if (spec.sentinel !== false) writeFileSync(join(modsDir, "gif-prepare-trial.enabled"), "");
  const assetsDir = join(root, "Assets");
  mkdirSync(assetsDir, { recursive: true });
  const gifAbs = join(assetsDir, "a.gif");
  writeFileSync(gifAbs, "gif-bytes-1234");
  const fileId = "fid1";
  const cacheDir = join(root, "Cache", "Gif", fileId);
  if (spec.writeSource !== false) {
    mkdirSync(cacheDir, { recursive: true });
    writeFileSync(join(cacheDir, "source.gif"), spec.sourceContent ?? "gif-bytes-1234");
  }
  const older = new Date("2020-01-01T00:00:00Z");
  const newer = new Date("2021-01-01T00:00:00Z");
  const srcAbs = join(cacheDir, "source.gif");
  if (spec.gifNewer) {
    utimesSync(srcAbs, older, older);
    utimesSync(gifAbs, newer, newer);
  } else if (spec.writeSource !== false) {
    utimesSync(gifAbs, older, older);
    utimesSync(srcAbs, newer, newer);
  }
  if (spec.atlasUuid) {
    const adir = join(root, "Cache", "Atlas", spec.atlasUuid);
    mkdirSync(adir, { recursive: true });
    writeFileSync(
      join(adir, "atlas.json"),
      JSON.stringify({
        spriteInfos: [{ autoname: "Sp0001" }, { autoname: "Sp0002" }],
      }),
    );
  }
  const calls: unknown[][] = [];
  const desc = {
    onImport: async (...args: unknown[]) => {
      calls.push(args);
      if (args[3] === true && spec.origFastResult !== undefined) return spec.origFastResult;
      return "imported";
    },
  };
  const registry = {
    A: {
      GetGFileTypeFromExt: (_e: string) => "GIFTYPE",
      GetDesc: (_t: string) => desc,
    },
  };
  class ProjHost {
    projectFolder = root;
    async _importSingle(): Promise<string> {
      return "ok";
    }
  }
  const projInst = new ProjHost();
  const logPath = join(root, "trial.jsonl");
  const marked = new Set<string>();
  gifPrepareTrial({
    ctx: "renderer",
    fs: realFs,
    path: realPath,
    modulesDir: modsDir,
    has: (id: string) => marked.has(id),
    mark: (id: string) => marked.add(id),
    log: () => undefined,
    manifest: {
      modules: [
        {
          id: "gif-prepare-trial",
          options: {
            registryModuleId: 5729,
            projectModuleId: 80115,
            logPath,
            ...(spec.enabledViaOpts ? { enabled: true } : {}),
          },
        },
      ],
    },
    requireModule: (id: number) => (id === 5729 ? registry : { Host: ProjHost }),
  });
  const meta = {
    fileId,
    ...(spec.atlasUuid ? { AtlasUUID: spec.atlasUuid } : {}),
  }; // no path at import time (measured on stock)
  const readLog = () => {
    try {
      return readFileSync(logPath, "utf8");
    } catch {
      return "";
    }
  };
  return { desc, calls, meta, readLog, projInst };
}

test("gif trial stays dormant without sentinel", async () => {
  const { desc, calls, meta } = makeCase({ sentinel: false });
  const branded = (desc.onImport as { __patchmodGifTrial?: boolean }).__patchmodGifTrial;
  assert.equal(branded, undefined);
  const r = await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(r, "imported");
  assert.equal(calls[0]![3], false);
});

test("gif trial activates via manifest opts.enabled without sentinel", async () => {
  const { desc, calls, meta, projInst } = makeCase({
    sentinel: false,
    enabledViaOpts: true,
  });
  await projInst._importSingle();
  await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(calls[0]![3], true);
});

test("gif trial forces prepare branch when source.gif is fresh", async () => {
  const { desc, calls, meta, readLog, projInst } = makeCase({});
  const branded = (desc.onImport as { __patchmodGifTrial?: boolean }).__patchmodGifTrial;
  assert.equal(branded, true);
  await projInst._importSingle(); // capture wrap records projectFolder
  const r = await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(r, "imported");
  assert.equal(calls[0]![3], true, "4th arg (prepare gate) must be forced true");
  assert.ok(readLog().includes('"event":"installed"'));
  assert.ok(readLog().includes('"event":"hit"'));
});

test("gif trial backfills spriteNames/SpriteID from atlas.json on fast path", async () => {
  const fastInfo: { spriteNames?: string[]; SpriteID?: string } = {};
  const { desc, meta, readLog, projInst } = makeCase({
    atlasUuid: "a-test-atlas",
    origFastResult: { info: fastInfo },
  });
  await projInst._importSingle();
  const r = (await desc.onImport("Assets\\a.gif", meta, null, false, undefined)) as {
    info: { spriteNames?: string[]; SpriteID?: string };
  };
  assert.deepEqual(r.info.spriteNames, ["Sp0001", "Sp0002"]);
  assert.equal(r.info.SpriteID, "Sp0001");
  assert.ok(readLog().includes('"event":"backfilled"'));
});

test("gif trial misses before project root is captured", async () => {
  const { desc, calls, meta, readLog } = makeCase({});
  await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(calls[0]![3], false);
  assert.ok(readLog().includes('"reason":"no-project-root"'));
});

test("gif trial passes through when gif is newer than source.gif", async () => {
  const { desc, calls, meta, readLog, projInst } = makeCase({ gifNewer: true });
  await projInst._importSingle();
  await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(calls[0]![3], false);
  assert.ok(readLog().includes('"reason":"gif-newer"'));
});

test("gif trial passes through on size mismatch", async () => {
  const { desc, calls, meta, readLog, projInst } = makeCase({ sourceContent: "short" });
  await projInst._importSingle();
  await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(calls[0]![3], false);
  assert.ok(readLog().includes('"reason":"size-mismatch"'));
});

test("gif trial passes through when source.gif is missing", async () => {
  const { desc, calls, meta, readLog, projInst } = makeCase({ writeSource: false });
  await projInst._importSingle();
  await desc.onImport("Assets\\a.gif", meta, null, false, undefined);
  assert.equal(calls[0]![3], false);
  assert.ok(readLog().includes('"reason":"no-source-gif"'));
});
