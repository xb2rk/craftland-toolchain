import assert from "node:assert/strict";
import {
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  existsSync as realExistsSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

const DIST_ROOT = resolve(__dirname, "..", "..");
const MODULES = join(DIST_ROOT, "runtime", "modules");

function loadModule(name: string): any {
  return require(join(MODULES, `${name}.js`));
}

function makeMarked(): {
  has: (id: string) => boolean;
  mark: (id: string) => void;
  set: Set<string>;
} {
  const set = new Set<string>();
  return { has: (id) => set.has(id), mark: (id) => set.add(id), set };
}

test("_proto-scan finds prototype/singleton owners and wraps once", () => {
  const protoScan = loadModule("_proto-scan");
  class Host {
    Run(): string {
      return "orig";
    }
  }
  const singleton = new Host();
  assert.equal(protoScan.candidates(null).length, 0);
  const cands = protoScan.candidates({ default: singleton });
  assert.equal(cands.length, 2);
  assert.equal(cands[1], singleton);
  const foundProto = protoScan.findMethodOwner({ H: Host }, "Run");
  assert.equal(foundProto.owner, Host.prototype);
  assert.equal(foundProto.ctor, Host);
  const foundInst = protoScan.findMethodOwner({ x: singleton }, "Run");
  assert.equal(foundInst.owner, singleton);
  assert.equal(foundInst.ctor, null);
  assert.equal(protoScan.findMethodOwner({}, "Nope"), null);

  let wrappedCalls = 0;
  const didWrap = protoScan.wrapOnce(
    Host.prototype,
    "Run",
    "brand-1",
    (orig: any) =>
      function (this: any) {
        wrappedCalls++;
        return `wrapped:${orig.call(this)}`;
      },
  );
  assert.equal(didWrap, true);
  assert.equal(singleton.Run(), "wrapped:orig");
  assert.equal(wrappedCalls, 1);
  assert.equal((Host.prototype.Run as any).__patchmodBrand, "brand-1");
  assert.equal(
    protoScan.wrapOnce(Host.prototype, "Run", "brand-1", () => () => "no"),
    false,
  );
  assert.equal(
    protoScan.wrapOnce(Host.prototype, "Missing", "brand", () => () => "no"),
    false,
  );
});

test("freeze-guard negative-caches existsSync and keeps live paths uncached", async () => {
  const freezeGuard = loadModule("freeze-guard");
  const fs = require("node:fs") as typeof import("node:fs");
  const tmp = mkdtempSync(join(tmpdir(), "craftland-freeze-"));
  const missing = join(tmp, "not-there.yet");
  const present = join(tmp, "here.txt");
  fs.writeFileSync(present, "x");
  const origExists = fs.existsSync;
  const marked = makeMarked();
  const api = {
    ctx: "renderer",
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    fs,
  };
  try {
    freezeGuard(api);
    const wrapped = fs.existsSync as any;
    const stats = wrapped.__patchmodFreezeGuard;
    assert.ok(stats);

    stats.underlying = 0;
    stats.cacheHits = 0;
    let allFalse = true;
    for (let i = 0; i < 20000; i++) {
      if (wrapped(missing) !== false) allFalse = false;
    }
    assert.equal(allFalse, true);
    assert.ok(stats.underlying <= 2, `underlying=${stats.underlying}`);
    assert.ok(stats.cacheHits > 0);

    fs.writeFileSync(missing, "now");
    assert.equal(wrapped(missing), true, "in-process write must invalidate the negative cache");
    fs.unlinkSync(missing);
    assert.equal(wrapped(missing), false);
    (fs.writeFileSync as any).__patchmodOrig(missing, "ext");
    assert.equal(wrapped(missing), false, "external write stays cached until TTL");
    await new Promise((r) => setTimeout(r, 90));
    assert.equal(wrapped(missing), true);

    stats.underlying = 0;
    wrapped(present);
    wrapped(present);
    assert.equal(stats.underlying, 2);
    fs.unlinkSync(present);
    assert.equal(wrapped(present), false);

    const pm = join(tmp, "_patchmods", "missing.json");
    stats.underlying = 0;
    stats.cacheHits = 0;
    wrapped(pm);
    wrapped(pm);
    wrapped(pm);
    assert.equal(stats.underlying, 3);
    assert.equal(stats.cacheHits, 0);

    stats.underlying = 0;
    const bufPath = Buffer.from(missing);
    assert.equal(wrapped(bufPath), true);
    assert.equal(stats.underlying, 1);

    freezeGuard(api);
    assert.equal(fs.existsSync, wrapped);

    const fs2: any = { existsSync: fs.existsSync };
    const orig2 = fs2.existsSync;
    freezeGuard({ ...api, ctx: "main", fs: fs2, has: () => false, mark: () => {} });
    assert.equal(fs2.existsSync, orig2);

    const art = join(tmp, "aSsEtS", "Art");
    fs.mkdirSync(art, { recursive: true });
    const sprite = join(art, "icon_effect_diamond.png");
    for (const dest of [sprite, sprite + ".meta", join(tmp, "outside.meta")]) {
      assert.equal(wrapped(dest), false);
      fs.copyFileSync(missing, dest);
      assert.equal(wrapped(dest), true);
      fs.unlinkSync(dest);
    }
  } finally {
    fs.existsSync = origExists;
    rmSync(tmp, { recursive: true, force: true });
  }
});

test("log-method-filters drops missing-script messages via wrapper", () => {
  const logMethodFilters = loadModule("log-method-filters");
  let calls: any[] = [];
  class Bridge {
    HandleLogMsg(e: any): any {
      calls.push(e);
      return "ok";
    }
  }
  const makeApi = (ctx: string, exportsObj: any, marked: ReturnType<typeof makeMarked>): any => ({
    ctx,
    manifest: { modules: [] },
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    whenModule: (_id: number, fn: (exp: any) => void) => {
      fn(exportsObj);
      return true;
    },
  });
  const marked = makeMarked();
  logMethodFilters(makeApi("renderer", { sy: Bridge }, marked));
  const inst = new Bridge();
  const origRef = Bridge.prototype.HandleLogMsg;
  assert.equal(marked.set.has("log-method-filters"), true);
  calls = [];
  assert.equal(inst.HandleLogMsg({ locKey: "missing script x" }), undefined);
  assert.equal(calls.length, 0);
  assert.equal(inst.HandleLogMsg({ locKey: "Script Missing" }), undefined);
  assert.equal(calls.length, 0);
  assert.equal(inst.HandleLogMsg({ locKey: "referenced script gone" }), undefined);
  assert.equal(calls.length, 0);
  assert.equal(inst.HandleLogMsg({ locKey: "loc", locParams: "asset is missing" }), undefined);
  assert.equal(calls.length, 0);
  assert.equal(inst.HandleLogMsg({ locKey: "hello", locParams: "p" }), "ok");
  assert.equal(calls.length, 1);
  assert.equal(inst.HandleLogMsg({}), "ok");
  assert.equal(calls.length, 2);
  calls = [];
  logMethodFilters(makeApi("renderer", { sy: Bridge }, makeMarked()));
  assert.equal(Bridge.prototype.HandleLogMsg, origRef);
  class Bridge2 {
    HandleLogMsg(): string {
      return "ok2";
    }
  }
  logMethodFilters(makeApi("main", { sy: Bridge2 }, makeMarked()));
  assert.equal(new Bridge2().HandleLogMsg(), "ok2");
});

test("cache-uptodate fast path and fallbacks", () => {
  const cacheUpToDate = loadModule("cache-uptodate");
  const BS = String.fromCharCode(92);
  let srcMtime = 1000;
  let infoMtime = 2000;
  let outExists = true;
  let statThrows = false;
  const infoPath = "/proj/Cache" + BS + "F1.info";
  const fakeFs = {
    statSync: (p: string) => {
      if (statThrows) throw new Error("statfail");
      if (p === "/proj/Assets/a.ogg") return { mtimeMs: srcMtime };
      if (p === infoPath) return { mtimeMs: infoMtime };
      throw new Error("ENOENT " + p);
    },
    readFileSync: (p: string) => {
      if (p === infoPath) return JSON.stringify({ infoMd5: "s", files: [{ path: BS + "out1" }] });
      throw new Error("ENOENT " + p);
    },
    existsSync: (p: string) => (p.endsWith("out1") ? outExists : false),
  };
  let origCalls = 0;
  class Ce {
    projectFolder = "/proj/";
    GetFullPath(e: string): string {
      return "/proj/Assets/" + e;
    }
    CheckCacheUpToDate(e: any, t: any, _a?: any): boolean {
      origCalls++;
      t.__infoMd5 = "H-" + e;
      return false;
    }
  }
  const marked = makeMarked();
  const api: any = {
    ctx: "renderer",
    manifest: {
      modules: [
        { id: "cache-uptodate", file: "modules/cache-uptodate.js", contexts: ["renderer"] },
      ],
    },
    fs: fakeFs,
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    whenModule: (_id: number, fn: (exp: any) => void) => {
      fn({ J: Ce });
      return true;
    },
  };
  cacheUpToDate(api);
  const inst = new Ce();
  assert.equal(marked.set.has("cache-uptodate"), true);
  const wrappedRef = Ce.prototype.CheckCacheUpToDate;
  origCalls = 0;
  const t1: any = { fileId: "F1", __infoMd5: "H-a.ogg" };
  assert.equal(inst.CheckCacheUpToDate("a.ogg", t1), true);
  assert.equal(origCalls, 0);
  assert.equal(t1.__infoMd5, "H-a.ogg");
  srcMtime = 3000;
  assert.equal(inst.CheckCacheUpToDate("a.ogg", { fileId: "F1", __infoMd5: "x" }), false);
  assert.equal(origCalls, 1);
  srcMtime = 1000;
  outExists = false;
  assert.equal(inst.CheckCacheUpToDate("a.ogg", { fileId: "F1", __infoMd5: "x" }), false);
  assert.equal(origCalls, 2);
  outExists = true;
  const t4: any = { fileId: "F1" };
  assert.equal(inst.CheckCacheUpToDate("a.ogg", t4), true);
  assert.equal(origCalls, 2);
  assert.equal(t4.__infoMd5, "s");
  statThrows = true;
  assert.equal(inst.CheckCacheUpToDate("a.ogg", { fileId: "F1", __infoMd5: "x" }), false);
  assert.equal(origCalls, 3);
  statThrows = false;
  cacheUpToDate({
    ...api,
    has: () => false,
    mark: () => {},
    whenModule: (_id: number, fn: (exp: any) => void) => {
      fn({});
      return true;
    },
  });
  assert.equal(Ce.prototype.CheckCacheUpToDate, wrappedRef);
  cacheUpToDate({ ...api, has: () => false, mark: () => {} });
  assert.equal(Ce.prototype.CheckCacheUpToDate, wrappedRef);
});

test("startup-cache caches only app:// GET 200 responses", async () => {
  const startupCache = loadModule("startup-cache");
  const pathMod = require("node:path") as typeof import("node:path");
  let mtime = 999;
  let statMode: "asar" | "local" | "throw" = "asar";
  const fakeFs = {
    statSync: (p: string) => {
      if (statMode === "throw") throw new Error("statfail");
      if (statMode === "asar" && p.includes("app.asar")) return { size: 100, mtimeMs: mtime };
      if (statMode === "local" && p.includes("LocalData")) return { size: 100, mtimeMs: mtime };
      throw new Error("ENOENT " + p);
    },
  };
  let registered: ((handler: any) => any) | null = null;
  const marked = makeMarked();
  const api: any = {
    ctx: "main",
    fs: fakeFs,
    path: pathMod,
    resourcesPath: "/res",
    localDataDir: "/res/LocalData",
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    onProtocolWrap: (fn: (handler: any) => any) => {
      registered = fn;
    },
  };
  startupCache(api);
  assert.equal(typeof registered, "function");
  assert.equal(marked.set.has("startup-cache"), true);
  let calls = 0;
  const handler = async (): Promise<any> => {
    calls++;
    return new Response("BODY" + calls, {
      status: 200,
      headers: { "Content-Type": "text/javascript" },
    });
  };
  const wrapped = registered!(handler);
  const r1 = await wrapped({ url: "app://./js/x.js", method: "GET" });
  assert.equal(calls, 1);
  assert.equal(await r1.text(), "BODY1");
  const r2 = await wrapped({ url: "app://./js/x.js", method: "GET" });
  assert.equal(calls, 1);
  assert.equal(await r2.text(), "BODY1");
  mtime = 1000;
  const r3 = await wrapped({ url: "app://./js/x.js", method: "GET" });
  assert.equal(calls, 2);
  assert.equal(await r3.text(), "BODY2");
  statMode = "throw";
  const r4 = await wrapped({ url: "app://./js/x.js", method: "GET" });
  assert.equal(calls, 3);
  assert.equal(await r4.text(), "BODY3");
  statMode = "asar";
  const r5 = await wrapped({ url: "app://./js/x.js", method: "POST" });
  assert.equal(calls, 4);
  assert.equal(await r5.text(), "BODY4");
  let calls500 = 0;
  const wrapped500 = registered!(async () => {
    calls500++;
    return new Response("ERR", { status: 500 });
  });
  await wrapped500({ url: "app://./js/y.js", method: "GET" });
  await wrapped500({ url: "app://./js/y.js", method: "GET" });
  assert.equal(calls500, 2);
  statMode = "local";
  mtime = 555;
  let localCalls = 0;
  const wrappedLocal = registered!(async () => {
    localCalls++;
    return new Response("LOCAL" + localCalls, { status: 200 });
  });
  const a = await wrappedLocal({ url: "app://./StreamingAssets/webgl/x.js", method: "GET" });
  const b = await wrappedLocal({ url: "app://./StreamingAssets/webgl/x.js", method: "GET" });
  assert.equal(localCalls, 1);
  assert.equal(await a.text(), "LOCAL1");
  assert.equal(await b.text(), "LOCAL1");
  const marked2 = makeMarked();
  let threw = false;
  try {
    startupCache({
      ...api,
      ctx: "renderer",
      has: marked2.has,
      mark: marked2.mark,
      onProtocolWrap: () => {
        throw new Error("must not register");
      },
    });
  } catch (_) {
    threw = true;
  }
  assert.equal(threw, false);
  assert.equal(marked2.set.has("startup-cache"), false);
});

test("freeze-guard eviction keeps hot paths via LRU touch", () => {
  const freezeGuard = loadModule("freeze-guard");
  const realNow = Date.now;
  let now = 500000;
  Date.now = () => now;
  try {
    const fakeFs: any = { existsSync: () => false };
    const marked = makeMarked();
    freezeGuard({ ctx: "renderer", has: marked.has, mark: marked.mark, fs: fakeFs });
    const wrapped = fakeFs.existsSync as any;
    const stats = wrapped.__patchmodFreezeGuard;
    for (let i = 0; i < 1024; i++) wrapped(`/lru/${i}`);
    const underlying = stats.underlying;
    wrapped("/lru/0"); // hit, moves /lru/0 to the LRU tail
    assert.equal(stats.underlying, underlying);
    wrapped("/lru/1024"); // evicts /lru/1, not /lru/0
    assert.equal(stats.underlying, underlying + 1);
    wrapped("/lru/0");
    assert.equal(stats.underlying, underlying + 1, "hot path survived eviction");
    wrapped("/lru/1");
    assert.equal(stats.underlying, underlying + 2, "oldest untouched path was evicted");
    assert.ok(stats.cacheHits >= 2);
  } finally {
    Date.now = realNow;
  }
});

test("startup-cache bounds entries and bytes with LRU eviction", async () => {
  const startupCache = loadModule("startup-cache");
  const pathMod = require("node:path") as typeof import("node:path");
  const fakeFs = { statSync: () => ({ size: 1, mtimeMs: 1 }) };
  let registered: ((handler: any) => any) | null = null;
  const makeApi = (options: any): any => ({
    ctx: "main",
    fs: fakeFs,
    path: pathMod,
    resourcesPath: "/res",
    has: () => false,
    mark: () => {},
    log: () => {},
    manifest: {
      modules: [
        { id: "startup-cache", file: "modules/startup-cache.js", contexts: ["main"], options },
      ],
    },
    onProtocolWrap: (fn: (handler: any) => any) => {
      registered = fn;
    },
  });
  startupCache(makeApi({ maxEntries: 2, maxBytes: 1024 * 1024 }));
  const wrapped = registered!(async (req: any) => req.__handler(req));
  const mk = (label: string, size: number): any => {
    const h: any = async () => new Response(label.repeat(size), { status: 200 });
    h.label = label;
    return h;
  };
  const hit = async (label: string, h: any): Promise<string> => {
    const resp = await wrapped({ url: `app:///${label}.js`, method: "GET", __handler: h });
    return await resp.text();
  };
  const a = mk("a", 10);
  const b = mk("b", 10);
  const c = mk("c", 10);
  await hit("a", a);
  await hit("b", b);
  await hit("a", a); // refresh A: order [B, A]
  await hit("c", c); // evict B (entry cap 2)
  assert.equal(await hit("a", a), "a".repeat(10));
  assert.equal(await hit("c", c), "c".repeat(10));
  // Byte cap: A(10)+C(10); refresh A, insert D(10) with maxBytes 25 -> evict C.
  startupCache(makeApi({ maxEntries: 8, maxBytes: 25 }));
  const wrapped2 = registered!(async (req: any) => req.__handler(req));
  const hit2 = async (label: string, h: any): Promise<string> => {
    const resp = await wrapped2({ url: `app:///${label}.js`, method: "GET", __handler: h });
    return await resp.text();
  };
  const d = mk("d", 10);
  await hit2("a", a);
  await hit2("c", c);
  await hit2("a", a);
  await hit2("d", d); // evict C by bytes
  assert.equal(await hit2("a", a), "a".repeat(10));
  assert.equal(await hit2("d", d), "d".repeat(10));
  let calls = 0;
  const c2: any = async () => {
    calls++;
    return new Response("cccccccccc", { status: 200 });
  };
  await hit2("c", c2); // C was evicted, so handler runs (counter not directly visible)
  assert.equal(calls, 1);
});

test("read-probe is dormant without sentinel and counts pass-through when enabled", () => {
  const readProbe = loadModule("read-probe");
  const fs = require("node:fs") as typeof import("node:fs");
  const os = require("node:os") as typeof import("node:os");
  const pathMod = require("node:path") as typeof import("node:path");
  const tmp = mkdtempSync(join(tmpdir(), "craftland-read-probe-"));
  const savedEnv = { TEMP: process.env.TEMP, TMP: process.env.TMP, TMPDIR: process.env.TMPDIR };
  process.env.TEMP = tmp;
  process.env.TMP = tmp;
  process.env.TMPDIR = tmp;
  const modulesDir = tmp;
  fs.mkdirSync(join(tmp, "modules"), { recursive: true });
  const dataFile = join(tmp, "Assets", "Scripts", "G1.fcg");
  fs.mkdirSync(pathMod.dirname(dataFile), { recursive: true });
  fs.writeFileSync(dataFile, "graph G1 {}\n");
  const marked = makeMarked();
  const makeApi = (ctx: string, dir: string): any => ({
    ctx,
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    fs,
    path: pathMod,
    modulesDir: dir,
  });
  const origRead = fs.readFileSync;
  const origExists = fs.existsSync;
  try {
    readProbe(makeApi("renderer", modulesDir));
    assert.equal(fs.readFileSync, origRead);
    fs.writeFileSync(join(modulesDir, "modules", "read-probe.enabled"), "");
    readProbe(makeApi("renderer", modulesDir));
    const wrapped = fs.readFileSync as any;
    assert.notEqual(wrapped, origRead);
    assert.ok(wrapped.__patchmodReadProbe);
    const markerFile = join(tmp, "fc-read-probe.jsonl");
    assert.equal(fs.existsSync(markerFile), true);
    assert.ok(fs.readFileSync(markerFile, "utf8").includes('"installed":true'));
    const c1 = fs.readFileSync(dataFile, "utf8");
    const c2 = fs.readFileSync(dataFile, "utf8");
    assert.equal(c1, "graph G1 {}\n");
    assert.equal(c2, c1);
    wrapped.__patchmodReadProbe.flush();
    const outFile = join(tmp, "fc-read-probe.jsonl");
    assert.equal(realExistsSync(outFile), true);
    const rec = JSON.parse(fs.readFileSync(outFile, "utf8").trim().split("\n").pop() as string);
    assert.ok(rec.totalReads >= 2);
    assert.ok(Array.isArray(rec.top) && rec.top.length >= 1);
    assert.equal(typeof rec.top[0].calls, "number");
    const before = fs.readFileSync;
    readProbe(makeApi("main", modulesDir));
    assert.equal(fs.readFileSync, before);
    if (wrapped.__patchmodOrig) fs.readFileSync = wrapped.__patchmodOrig;
  } finally {
    fs.readFileSync = origRead;
    if (origExists) fs.existsSync = origExists;
    process.env.TEMP = savedEnv.TEMP;
    process.env.TMP = savedEnv.TMP;
    process.env.TMPDIR = savedEnv.TMPDIR;
    rmSync(tmp, { recursive: true, force: true });
  }
});

test("compile-dedupe default key ignores EditorGen raw drift and compiler recopy, sees content changes", async () => {
  const compileDedupe = loadModule("compile-dedupe");
  const fs = require("node:fs") as typeof import("node:fs");
  const pathMod = require("node:path") as typeof import("node:path");
  const tmp = mkdtempSync(join(tmpdir(), "craftland-dedupe-key-"));
  try {
    const exe = join(tmp, "fccompile_external.exe");
    fs.writeFileSync(exe, "EXE-CONTENT-1");
    const genDir = join(tmp, "editorGen");
    const outDir = join(tmp, "compiled");
    const proj = join(tmp, "proj");
    for (const d of [genDir, outDir, join(proj, "Assets")]) fs.mkdirSync(d, { recursive: true });
    fs.writeFileSync(join(genDir, "EditorGenLib.fcc"), "LIB-1");
    fs.writeFileSync(
      join(genDir, "EditorGenSymbol.json"),
      '{"s":"EDITOR_GEN_RESOURCE_REGISTERATION_IDabc123"}',
    );
    fs.writeFileSync(join(proj, "Assets", "a.fcg"), "graph a {}");
    fs.writeFileSync(join(proj, "fcconfig.json"), "{}");
    fs.writeFileSync(join(outDir, "ScriptManifest.json"), "{}");
    class Host {
      calls = 0;
      editorGenPath = genDir;
      compiledOutputPath = outDir;
      async CallCompiler(): Promise<any> {
        this.calls++;
        return null;
      }
    }
    const api: any = {
      ctx: "renderer",
      has: () => false,
      mark: () => {},
      log: () => {},
      fs,
      path: pathMod,
      manifest: { modules: [{ id: "compile-dedupe", options: { hostModuleId: 26194 } }] },
      requireModule: (id: number) => {
        if (id !== 26194) throw new Error("bad id");
        return { Host };
      },
      whenModule: () => false,
    };
    compileDedupe(api);
    const h = new Host();
    const args: any[] = [exe, ["-i", "Assets"], { cwd: proj, env: {} }];
    await (h as any).CallCompiler(...args);
    assert.equal(h.calls, 1);
    await (h as any).CallCompiler(...args);
    assert.equal(h.calls, 1, "unchanged inputs must memoize");
    // Volatile EditorGen drift: raw lib bytes + registration suffix churn.
    fs.writeFileSync(join(genDir, "EditorGenLib.fcc"), "LIB-2-CHANGED");
    fs.writeFileSync(
      join(genDir, "EditorGenSymbol.json"),
      '{"s":"EDITOR_GEN_RESOURCE_REGISTERATION_IDzzz999"}',
    );
    await (h as any).CallCompiler(...args);
    assert.equal(h.calls, 1, "EditorGen raw drift must not bust the key");
    // Compiler recopied with identical bytes but a fresh mtime.
    const later = new Date(Date.now() + 60000);
    fs.utimesSync(exe, later, later);
    await (h as any).CallCompiler(...args);
    assert.equal(h.calls, 1, "compiler recopy with identical content must not bust the key");
    // Real compiler content change must bust.
    fs.writeFileSync(exe, "EXE-CONTENT-2-LONGER");
    await (h as any).CallCompiler(...args);
    assert.equal(h.calls, 2, "compiler content change must bust the key");
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
});

test("compile-dedupe regen invalidates memoize so stale outputs cannot pair with fresh EditorGen", async () => {
  const compileDedupe = loadModule("compile-dedupe");
  class Host {
    calls = 0;
    async GenerateEditorLib(): Promise<string> {
      return "regen-ok";
    }
    async CallCompiler(): Promise<any> {
      this.calls++;
      return null;
    }
  }
  const marked = makeMarked();
  compileDedupe({
    ctx: "renderer",
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    fs: require("fs"),
    path: require("path"),
    manifest: {
      modules: [
        { id: "compile-dedupe", options: { hostModuleId: 26194, keyFn: () => "epoch-key" } },
      ],
    },
    requireModule: (id: number) => {
      if (id !== 26194) throw new Error("bad id");
      return { Host };
    },
    whenModule: () => false,
  } as any);
  const h = new Host();
  await h.CallCompiler();
  assert.equal(h.calls, 1);
  await h.CallCompiler();
  assert.equal(h.calls, 1, "same key without regen must memoize");
  await h.GenerateEditorLib();
  await h.CallCompiler();
  assert.equal(h.calls, 2, "regen must invalidate the memoized compile");
  await h.CallCompiler();
  assert.equal(h.calls, 2, "memoize re-arms after the post-regen compile");
});

test("compile-dedupe scheduler serializes distinct keys, verifies outputs, drops queued on cancel", async () => {
  const compileDedupe = loadModule("compile-dedupe");
  function makeApi(keyFn: any, HostClass: any): any {
    const marked = makeMarked();
    return {
      ctx: "renderer",
      has: marked.has,
      mark: marked.mark,
      log: () => {},
      fs: require("fs"),
      path: require("path"),
      manifest: { modules: [{ id: "compile-dedupe", options: { hostModuleId: 26194, keyFn } }] },
      requireModule: (id: number) => {
        if (id !== 26194) throw new Error("bad id");
        return { Host: HostClass };
      },
      whenModule: () => false,
    };
  }
  // Distinct keys never spawn concurrently (serialized through tail chain).
  {
    class HostSlow {
      calls = 0;
      active = 0;
      maxActive = 0;
      async CallCompiler(): Promise<any> {
        this.calls++;
        this.active++;
        this.maxActive = Math.max(this.maxActive, this.active);
        await new Promise((r) => setTimeout(r, 40));
        this.active--;
        return null;
      }
    }
    let seq = 0;
    compileDedupe(makeApi(() => "seq-" + ++seq, HostSlow));
    const h = new HostSlow();
    const rs = await Promise.all([h.CallCompiler(), h.CallCompiler(), h.CallCompiler()]);
    assert.equal(h.calls, 3);
    assert.equal(h.maxActive, 1);
    assert.ok(rs.every((r) => r === null));
  }
  // Memoize hit requires compiled outputs to exist on disk.
  {
    class HostOut {
      calls = 0;
      compiledOutputPath = "";
      editorGenPath = "";
      async CallCompiler(): Promise<any> {
        this.calls++;
        return null;
      }
    }
    compileDedupe(makeApi(() => "out-key", HostOut));
    const h = new HostOut();
    const base = mkdtempSync(join(tmpdir(), "fc-dedupe-out-"));
    try {
      h.compiledOutputPath = join(base, "out");
      h.editorGenPath = join(base, "gen");
      mkdirSync(h.compiledOutputPath);
      mkdirSync(h.editorGenPath);
      await h.CallCompiler();
      await h.CallCompiler();
      assert.equal(h.calls, 2, "empty output dirs must miss the memoize cache");
      const { writeFileSync } = require("fs");
      writeFileSync(join(h.compiledOutputPath, "ScriptManifest.json"), "{}");
      writeFileSync(join(h.editorGenPath, "EditorGenLib.fcc"), "x");
      writeFileSync(join(h.editorGenPath, "EditorGenSymbol.json"), "{}");
      await h.CallCompiler();
      assert.equal(h.calls, 2, "present outputs must hit the memoize cache");
    } finally {
      rmSync(base, { recursive: true, force: true });
    }
  }
  // CancelCompile while a call is queued drops the queued spawn.
  {
    class HostCancel {
      calls = 0;
      cancelCalls = 0;
      CancelCompile(): void {
        this.cancelCalls++;
      }
      async CallCompiler(): Promise<any> {
        this.calls++;
        await new Promise((r) => setTimeout(r, 90));
        return null;
      }
    }
    let seq2 = 0;
    compileDedupe(makeApi(() => "cx-" + ++seq2, HostCancel));
    const h = new HostCancel();
    const first = h.CallCompiler();
    const second = h.CallCompiler();
    await new Promise((r) => setTimeout(r, 15));
    h.CancelCompile();
    const r1 = await first;
    const r2 = await second;
    assert.equal(r1, null);
    assert.ok(r2 instanceof Error, "queued call must be dropped after cancel");
    assert.equal(h.calls, 1);
  }
});

test("compile-dedupe coalesces, memoizes, respects regen, DI and strict scopes", async () => {
  const compileDedupe = loadModule("compile-dedupe");
  class Host {
    calls = 0;
    genCalls = 0;
    delayMs = 30;
    failNext = false;
    genDelayMs = 0;
    async GenerateEditorLib(): Promise<string> {
      this.genCalls++;
      await new Promise((r) => setTimeout(r, this.genDelayMs || 0));
      return "regen-ok";
    }
    async CallCompiler(..._args: any[]): Promise<any> {
      this.calls++;
      await new Promise((r) => setTimeout(r, this.delayMs));
      if (this.failNext) {
        this.failNext = false;
        return new Error("spawn failed");
      }
      return null;
    }
  }
  let currentKey = "k1";
  const marked = makeMarked();
  const api: any = {
    ctx: "renderer",
    has: marked.has,
    mark: marked.mark,
    log: () => {},
    manifest: {
      modules: [
        { id: "compile-dedupe", options: { hostModuleId: 26194, keyFn: () => currentKey } },
      ],
    },
    requireModule: (id: number) => {
      if (id !== 26194) throw new Error("bad id");
      return { Host };
    },
    whenModule: () => false,
  };
  compileDedupe(api);
  const h = new Host();
  h.calls = 0;
  const rs = await Promise.all([h.CallCompiler(), h.CallCompiler(), h.CallCompiler()]);
  assert.equal(h.calls, 1);
  assert.ok(rs.every((r) => r === null));
  const r2 = await h.CallCompiler();
  assert.equal(h.calls, 1);
  assert.equal(r2, null);
  currentKey = "k2";
  await h.CallCompiler();
  assert.equal(h.calls, 2);
  h.genDelayMs = 120;
  h.calls = 0;
  currentKey = "k3";
  const genP = h.GenerateEditorLib();
  const callP = h.CallCompiler();
  assert.equal(h.calls, 0);
  await genP;
  await callP;
  assert.equal(h.calls, 1);
  h.failNext = true;
  currentKey = "k4";
  h.calls = 0;
  const rf = await h.CallCompiler();
  const rr = await h.CallCompiler();
  assert.equal(h.calls, 2);
  assert.equal(rr, null);
  assert.ok(rf instanceof Error);
  compileDedupe(api);
  currentKey = "k5";
  h.calls = 0;
  await h.CallCompiler();
  assert.equal(h.calls, 1);

  // DI-shaped binding: pre-registered and deferred registration.
  function makeDiApi(HostClass: any, mode: "pre" | "post" | "none"): any {
    const token: any = function () {};
    token.toString = () => "reserved.mod.ugclanguage";
    const listeners: Array<(tok: any) => void> = [];
    const mods = new Map<any, any>();
    const container = {
      Get: (tok: any) => mods.get(tok),
      Register: (tok: any, inst: any) => {
        if (!mods.has(tok)) {
          mods.set(tok, inst);
          listeners.slice().forEach((fn) => fn(tok));
        }
      },
      OnRegistered: {
        Listen: (fn: (tok: any) => void) => {
          listeners.push(fn);
        },
      },
    };
    const marked2 = makeMarked();
    const inst = new HostClass();
    const api2: any = {
      ctx: "renderer",
      has: marked2.has,
      mark: marked2.mark,
      log: () => {},
      manifest: {
        modules: [
          { id: "compile-dedupe", options: { hostModuleId: 26194, keyFn: () => "di-key" } },
        ],
      },
      requireModule: (id: number) => {
        if (id === 32492) return { V: container };
        if (id === 95228) return { j_: token };
        if (id === 71727)
          return {
            f: (name: string) => (name === "reserved.mod.ugclanguage" ? token : function () {}),
          };
        if (id === 26194) return {};
        throw new Error("bad id " + id);
      },
      whenModule: () => false,
    };
    if (mode === "pre") container.Register(token, inst);
    return { api: api2, container, token, inst };
  }
  class HostDI1 {
    calls = 0;
    async CallCompiler(): Promise<any> {
      this.calls++;
      await new Promise((r) => setTimeout(r, 10));
      return null;
    }
  }
  class HostDI2 {
    calls = 0;
    async CallCompiler(): Promise<any> {
      this.calls++;
      await new Promise((r) => setTimeout(r, 10));
      return null;
    }
  }
  async function diCoalesceCheck(inst: any): Promise<void> {
    const drs = await Promise.all([inst.CallCompiler(), inst.CallCompiler()]);
    const dr2 = await inst.CallCompiler();
    assert.equal(inst.calls, 1);
    assert.ok(drs.every((r: any) => r === null));
    assert.equal(dr2, null);
  }
  {
    const d = makeDiApi(HostDI1, "pre");
    compileDedupe(d.api);
    await diCoalesceCheck(d.inst);
  }
  {
    const d = makeDiApi(HostDI2, "post");
    compileDedupe(d.api);
    assert.equal((HostDI2.prototype.CallCompiler as any).__patchmodDedupe, undefined);
    d.container.Register(d.token, d.inst);
    assert.equal((HostDI2.prototype.CallCompiler as any).__patchmodDedupe, true);
    await diCoalesceCheck(d.inst);
  }

  class HostNull {
    calls = 0;
    async CallCompiler(): Promise<any> {
      this.calls++;
      return null;
    }
  }
  {
    const marked3 = makeMarked();
    const api3: any = {
      ctx: "renderer",
      has: marked3.has,
      mark: marked3.mark,
      log: () => {},
      manifest: {
        modules: [
          { id: "compile-dedupe", options: { hostModuleId: 26194, keyFn: () => "null-key" } },
        ],
      },
      requireModule: (id: number) => {
        if (id !== 26194) throw new Error("bad id");
        return { Host: HostNull };
      },
      whenModule: () => false,
    };
    compileDedupe(api3);
    const hn = new HostNull();
    const a1 = await hn.CallCompiler();
    const a2 = await hn.CallCompiler();
    assert.equal(hn.calls, 1);
    assert.equal(a1, null);
    assert.equal(a2, null);
  }

  class HostWeird {
    calls = 0;
    mode: "undefined" | "string" = "undefined";
    async CallCompiler(): Promise<any> {
      this.calls++;
      if (this.mode === "undefined") return undefined;
      return "OK";
    }
  }
  {
    const marked4 = makeMarked();
    const api4: any = {
      ctx: "renderer",
      has: marked4.has,
      mark: marked4.mark,
      log: () => {},
      manifest: {
        modules: [
          { id: "compile-dedupe", options: { hostModuleId: 26194, keyFn: () => "weird-key" } },
        ],
      },
      requireModule: (id: number) => {
        if (id !== 26194) throw new Error("bad id");
        return { Host: HostWeird };
      },
      whenModule: () => false,
    };
    compileDedupe(api4);
    const hw = new HostWeird();
    await hw.CallCompiler();
    await hw.CallCompiler();
    assert.equal(hw.calls, 2);
    hw.mode = "string";
    await hw.CallCompiler();
    await hw.CallCompiler();
    assert.equal(hw.calls, 4);
  }

  // Strict preview always spawns, publish/build/-c bypass dedupe.
  for (const project of ["PlantsVsZombiesFCC", "DigAPet", "Other"]) {
    const strict = new Host();
    currentKey = "strict-" + project;
    const cwd = "D:\\Craftland Projects\\" + project;
    const env: any = { FCC_BUILD_KIND: "preview", FCC_PHASE310_ONLY: "1" };
    await strict.CallCompiler("fccompile_external.exe", ["-g"], { cwd, env });
    await strict.CallCompiler("fccompile_external.exe", ["-g"], { cwd, env });
    assert.equal(strict.calls, project === "Other" ? 1 : 2);
    env.FCC_BUILD_KIND = "publish";
    const before = strict.calls;
    await strict.CallCompiler("fccompile_external.exe", ["-g", "-c"], { cwd, env });
    await strict.CallCompiler("fccompile_external.exe", ["-g", "-c"], { cwd, env });
    assert.equal(strict.calls, before + 2);
  }
});
