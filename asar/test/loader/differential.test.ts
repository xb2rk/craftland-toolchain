import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

const DIST_ROOT = resolve(__dirname, "..", "..");
const NEW_MODULES = join(DIST_ROOT, "runtime", "modules");
const ORACLE_MODULES =
  process.env.FC_PATCHER_ORACLE_MODULES ??
  resolve(DIST_ROOT, "..", "..", "..", "craftland-patcher", "asar", "runtime", "modules");
const HAS_ORACLE = existsSync(join(ORACLE_MODULES, "_proto-scan.js"));

function loadNew(name: string): any {
  return require(join(NEW_MODULES, `${name}.js`));
}

function loadOracle(name: string): any {
  return require(join(ORACLE_MODULES, `${name}.js`));
}

function makeMarked(): {
  has: (id: string) => boolean;
  mark: (id: string) => void;
  marked: string[];
} {
  const set = new Set<string>();
  const marked: string[] = [];
  return {
    has: (id) => set.has(id),
    mark: (id) => {
      set.add(id);
      marked.push(id);
    },
    marked,
  };
}

function diffRun(name: string, scenario: (mod: any) => any): void {
  const oracle = scenario(loadOracle(name));
  const fresh = scenario(loadNew(name));
  assert.deepEqual(fresh, oracle, `differential mismatch for ${name}`);
}

test("differential: _proto-scan lookup and wrap-once behavior", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  diffRun("_proto-scan", (mod) => {
    class Host {
      Run(): string {
        return "orig";
      }
    }
    const singleton = new Host();
    const exportsObj = { default: singleton, H: Host };
    const label = (v: any): string =>
      v === exportsObj
        ? "exports"
        : v === singleton
          ? "singleton"
          : v === Host
            ? "host"
            : v === Host.prototype
              ? "proto"
              : v === undefined
                ? "undefined"
                : "other";
    const foundProto = mod.findMethodOwner({ H: Host }, "Run");
    const foundInst = mod.findMethodOwner({ x: singleton }, "Run");
    let wrappedCalls = 0;
    let firstCall = "";
    const wrap1 = mod.wrapOnce(
      Host.prototype,
      "Run",
      "brand-1",
      (orig: any) =>
        function (this: any) {
          wrappedCalls++;
          firstCall = orig.call(this);
          return `wrapped:${firstCall}`;
        },
    );
    const value1 = new Host().Run();
    const value2 = new Host().Run();
    return {
      candsNull: mod.candidates(null).length,
      cands: mod.candidates(exportsObj).map(label),
      foundProto: foundProto && { owner: label(foundProto.owner), ctor: label(foundProto.ctor) },
      foundInst: foundInst && { owner: label(foundInst.owner), ctor: label(foundInst.ctor) },
      missing: mod.findMethodOwner({}, "Nope"),
      wrap1,
      value1,
      value2,
      wrappedCalls,
      firstCall,
      brand: (Host.prototype.Run as any).__patchmodBrand,
      hasOrig: typeof (Host.prototype.Run as any).__patchmodOrig === "function",
      wrapAgain: mod.wrapOnce(Host.prototype, "Run", "brand-1", () => () => "no"),
      wrapOtherBrand: mod.wrapOnce(
        Host.prototype,
        "Run",
        "brand-2",
        (orig: any) =>
          function (this: any) {
            return `second:${orig.call(this)}`;
          },
      ),
      value3: new Host().Run(),
      brand3: (Host.prototype.Run as any).__patchmodBrand,
      wrapMissing: mod.wrapOnce(Host.prototype, "Missing", "brand", () => () => "no"),
      wrapBadFactory: mod.wrapOnce(Host.prototype, "Run", "brand-bad", () => "not-a-function"),
    };
  });
});

test("differential: freeze-guard negative-cache, allowlist and fifo behavior", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  const realNow = Date.now;
  try {
    diffRun("freeze-guard", (mod) => {
      let now = 1000;
      Date.now = () => now;
      const present = new Set<string>(["/live/here.txt"]);
      let underlyingCalls = 0;
      let lastArg: any = null;
      const fakeFs: any = {
        existsSync(p: any): boolean {
          underlyingCalls++;
          lastArg = p;
          if (p === "/throw") throw new Error("boom");
          return typeof p === "string" && present.has(p);
        },
      };
      const marked = makeMarked();
      const logs: string[] = [];
      const api: any = {
        ctx: "renderer",
        has: marked.has,
        mark: marked.mark,
        log: (id: string, msg: string) => logs.push(`${id}:${msg}`),
        fs: fakeFs,
      };
      const orig = fakeFs.existsSync;
      mod(api);
      const wrapped = fakeFs.existsSync as any;
      const stats = wrapped.__patchmodFreezeGuard;
      const probe = (p: any): any => {
        try {
          return { ok: true, r: wrapped(p) };
        } catch (err: any) {
          return { ok: false, err: String(err && err.message) };
        }
      };
      const out: any[] = [];
      const snap = (label: string, r: any): void => {
        out.push({
          label,
          r,
          underlying: stats.underlying,
          cacheHits: stats.cacheHits,
          underlyingCalls,
        });
      };
      const missing = "/proj/missing.fcg";
      snap("miss1", probe(missing));
      snap("miss2", probe(missing));
      snap("miss3", probe(missing));
      now = 1070;
      snap("miss-at-ttl-edge", probe(missing));
      now = 1090;
      snap("miss-after-ttl", probe(missing));
      snap("live1", probe("/live/here.txt"));
      snap("live2", probe("/live/here.txt"));
      present.delete("/live/here.txt");
      snap("deleted", probe("/live/here.txt"));
      present.add("/live/here.txt");
      for (const [label, p] of [
        ["patchmods1", "C:\\proj\\_patchmods\\a.json"],
        ["patchmods2", "C:\\proj\\_patchmods\\a.json"],
        ["assets1", "C:\\proj\\Assets\\a.png"],
        ["assets2", "C:\\proj\\Assets\\a.png"],
        ["meta1", "C:\\proj\\icon.png.meta"],
        ["meta2", "C:\\proj\\icon.png.meta"],
        ["temp-build1", "C:\\proj\\Temp\\build\\x"],
        ["temp-build2", "C:\\proj\\Temp\\build\\x"],
        ["cache1", "C:/proj/cache/x"],
        ["cache2", "C:/proj/cache/x"],
      ] as const) {
        snap(label, probe(p));
      }
      snap("buffer", probe(Buffer.from(missing)));
      snap("null", probe(null));
      snap("throw-path", probe("/throw"));
      const marksAfterFirst = marked.marked.slice();
      const logsAfterFirst = logs.slice();

      // Repeat install via brand carries mark but does not wrap again.
      const marked2 = makeMarked();
      mod({ ...api, has: marked2.has, mark: marked2.mark, fs: fakeFs });
      const secondSame = fakeFs.existsSync === wrapped;

      // Renderer-only and has()-short-circuit guards.
      const otherFs: any = { existsSync: () => false };
      const otherOrig = otherFs.existsSync;
      const marked3 = makeMarked();
      mod({ ...api, ctx: "main", has: marked3.has, mark: marked3.mark, fs: otherFs });
      const untouchedMain = otherFs.existsSync === otherOrig;

      // Frozen fs object: assignment throws, caught silently, no mark.
      const frozenFs = Object.freeze({ existsSync: () => false });
      const marked4 = makeMarked();
      let threw = false;
      try {
        mod({ ...api, has: marked4.has, mark: marked4.mark, fs: frozenFs, log: undefined });
      } catch (_) {
        threw = true;
      }
      return {
        out,
        statsFinal: { underlying: stats.underlying, cacheHits: stats.cacheHits },
        hasStats: !!wrapped.__patchmodFreezeGuard,
        hasOrig: wrapped.__patchmodOrig === orig,
        marksAfterFirst,
        logsAfterFirst,
        marks2: marked2.marked,
        secondSame,
        untouchedMain,
        marks3: marked3.marked,
        lastArg: typeof lastArg,
        frozeThrew: threw,
        marks4: marked4.marked,
      };
    });
  } finally {
    Date.now = realNow;
  }
});

test("differential: log-method-filters predicate and host scan", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  diffRun("log-method-filters", (mod) => {
    class Bridge {
      calls: any[] = [];
      HandleLogMsg(e: any): any {
        this.calls.push(e);
        return { forwarded: e };
      }
    }
    const marked = makeMarked();
    const logs: string[] = [];
    const makeApi = (
      ctx: string,
      exp: any,
      m: ReturnType<typeof makeMarked>,
      lg: string[],
    ): any => ({
      ctx,
      manifest: {
        modules: [{ id: "log-method-filters", options: { moduleId: 93161, whenTimeoutMs: 5 } }],
      },
      has: m.has,
      mark: m.mark,
      log: (id: string, msg: string) => lg.push(`${id}:${msg}`),
      whenModule: (_id: number, fn: (exp: any) => void) => {
        fn(exp);
        return true;
      },
    });
    const origProto = Bridge.prototype.HandleLogMsg;
    mod(makeApi("renderer", { sy: Bridge }, marked, logs));
    const inst = new Bridge();
    const inputs: any[] = [
      { locKey: "missing script x" },
      { locKey: "Script MISSING" },
      { locKey: "referenced script gone" },
      { locKey: "loc", locParams: "asset is missing" },
      { locKey: "loc", locParams: { toString: () => "is missing now" } },
      { locKey: "hello", locParams: "p" },
      {},
      null,
      { locKey: 42 },
      { locKey: "ok", locParams: 3 },
    ];
    const results = inputs.map((e) => {
      try {
        return { ok: true, value: inst.HandleLogMsg(e) };
      } catch (err: any) {
        return { ok: false, err: String(err && err.message) };
      }
    });
    const calls = inst.calls.slice();
    const firstWrapped = Bridge.prototype.HandleLogMsg;

    // Idempotent reinstall via api.has() does not rewrap.
    mod(makeApi("renderer", { sy: Bridge }, marked, logs));
    const sameAfterHas = Bridge.prototype.HandleLogMsg === firstWrapped;

    // Fresh class + has() false, wrapper brand already present: wrapOnce no-op
    // but module does not mark.
    const marked2 = makeMarked();
    const logs2: string[] = [];
    class Bridge2 {
      HandleLogMsg(e: any): any {
        return e;
      }
    }
    const first = Bridge2.prototype.HandleLogMsg;
    mod(makeApi("renderer", { sy: Bridge2 }, marked2, logs2));
    const wrappedOnce = Bridge2.prototype.HandleLogMsg !== first;
    mod(makeApi("renderer", { sy: Bridge2 }, marked2, logs2));
    const sameTwice =
      Bridge2.prototype.HandleLogMsg !== first &&
      (Bridge2.prototype.HandleLogMsg as any).__patchmodBrand === "__patchmodLogMethodFilters";
    const secondMarkedOnce = marked2.marked.length;

    // Context guard + missing host branch.
    const marked3 = makeMarked();
    const logs3: string[] = [];
    class Bridge3 {
      HandleLogMsg(): string {
        return "untouched";
      }
    }
    const orig3 = Bridge3.prototype.HandleLogMsg;
    mod(makeApi("main", { sy: Bridge3 }, marked3, logs3));
    mod(makeApi("renderer", {}, marked3, logs3));
    return {
      results,
      calls,
      marked: marked.marked,
      logs,
      hasOrig: (Bridge.prototype.HandleLogMsg as any).__patchmodOrig === origProto,
      brand: (Bridge.prototype.HandleLogMsg as any).__patchmodBrand,
      sameAfterHas,
      wrappedOnce,
      sameTwice,
      secondMarkedOnce,
      marked3: marked3.marked,
      logs3,
      untouched3: Bridge3.prototype.HandleLogMsg === orig3,
    };
  });
});

test("differential: cache-uptodate fast path and miss fallbacks", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  diffRun("cache-uptodate", (mod) => {
    const BS = String.fromCharCode(92);
    let srcMtime = 1000;
    let infoMtime = 2000;
    let outExists = true;
    let statMode: "ok" | "throw" | "null-src" = "ok";
    let snapRaw = JSON.stringify({ infoMd5: "s", files: [{ path: BS + "out1" }] });
    const infoPath = "/proj/Cache" + BS + "F1.info";
    const fsCalls: string[] = [];
    const fakeFs: any = {
      statSync(p: string) {
        fsCalls.push(`stat:${p}`);
        if (statMode === "throw") throw new Error("statfail");
        if (statMode === "null-src" && p === "/proj/Assets/a.ogg") return null;
        if (p === "/proj/Assets/a.ogg") return { mtimeMs: srcMtime };
        if (p === infoPath) return { mtimeMs: infoMtime };
        throw new Error("ENOENT " + p);
      },
      readFileSync(p: string) {
        fsCalls.push(`read:${p}`);
        if (p === infoPath) return snapRaw;
        throw new Error("ENOENT " + p);
      },
      existsSync(p: string) {
        const ok = p.endsWith("out1") ? outExists : false;
        fsCalls.push(`exists:${p}:${ok}`);
        return ok;
      },
    };
    let origCalls = 0;
    class Ce {
      projectFolder = "/proj/";
      origBehavior(e: string, t: any, _a?: any): boolean {
        origCalls++;
        t.__infoMd5 = "H-" + e;
        return false;
      }
      GetFullPath(e: string): string {
        return "/proj/Assets/" + e;
      }
      CheckCacheUpToDate(e: any, t: any, a?: any): boolean {
        return this.origBehavior(e, t, a);
      }
    }
    const marked = makeMarked();
    const logs: string[] = [];
    const api: any = {
      ctx: "renderer",
      manifest: {
        modules: [{ id: "cache-uptodate", options: { moduleId: 80115, whenTimeoutMs: 5 } }],
      },
      fs: fakeFs,
      has: marked.has,
      mark: marked.mark,
      log: (id: string, msg: string) => logs.push(`${id}:${msg}`),
      whenModule: (_id: number, fn: (exp: any) => void) => {
        fn({ J: Ce });
        return true;
      },
    };
    mod(api);
    const inst = new Ce();
    const results: any[] = [];
    const run = (label: string, e: any, t: any, a?: any): void => {
      const before = origCalls;
      try {
        const r = inst.CheckCacheUpToDate(e, t, a);
        results.push({
          label,
          ok: true,
          r,
          md5: t && typeof t === "object" ? t.__infoMd5 : undefined,
          origDelta: origCalls - before,
        });
      } catch (err: any) {
        results.push({
          label,
          ok: false,
          err: String(err && err.message),
          origDelta: origCalls - before,
        });
      }
    };
    const t1: any = { fileId: "F1", __infoMd5: "H-a.ogg" };
    run("fast-hit-preset", "a.ogg", t1);
    run("fast-hit-empty-md5", "a.ogg", { fileId: "F1", __infoMd5: "" });
    run("fast-hit-no-md5", "a.ogg", { fileId: "F1" });
    run("fast-hit-nonstring-md5", "a.ogg", { fileId: "F1", __infoMd5: 7 });
    srcMtime = 3000;
    run("source-newer", "a.ogg", { fileId: "F1", __infoMd5: "x" });
    srcMtime = 1000;
    outExists = false;
    run("output-missing", "a.ogg", { fileId: "F1", __infoMd5: "x" });
    outExists = true;
    run("no-fileid-null", "a.ogg", { fileId: null });
    run("no-fileid-undef", "a.ogg", {});
    run("no-meta", "a.ogg", null);
    run("meta-number", "a.ogg", 5);
    statMode = "throw";
    run("stat-throw", "a.ogg", { fileId: "F1", __infoMd5: "x" });
    statMode = "null-src";
    run("stat-null", "a.ogg", { fileId: "F1", __infoMd5: "x" });
    statMode = "ok";
    snapRaw = JSON.stringify({ infoMd5: "s2" });
    run("snap-no-files", "a.ogg", { fileId: "F1", __infoMd5: "x" });
    snapRaw = "not json";
    run("snap-bad-json", "a.ogg", { fileId: "F1", __infoMd5: "x" });
    snapRaw = JSON.stringify({ infoMd5: "s", files: [{ path: BS + "out1" }] });

    const firstMarkCount = marked.marked.length;

    // Fallback binding via requireModule (no whenModule).
    class Ce2 {
      GetFullPath(): string {
        return "";
      }
      CheckCacheUpToDate(): boolean {
        return false;
      }
    }
    const marked2 = makeMarked();
    const logs2: string[] = [];
    mod({
      ctx: "renderer",
      manifest: { modules: [{ id: "cache-uptodate", options: { moduleId: 80115 } }] },
      fs: fakeFs,
      has: marked2.has,
      mark: marked2.mark,
      log: (id: string, msg: string) => logs2.push(`${id}:${msg}`),
      requireModule: (id: number) => {
        if (id !== 80115) throw new Error("bad id " + id);
        return { K: Ce2 };
      },
    });

    // Missing host leaves stock behavior and logs.
    const marked3 = makeMarked();
    const logs3: string[] = [];
    class Ce3 {
      CheckCacheUpToDate(): boolean {
        return true;
      }
    }
    const orig3 = Ce3.prototype.CheckCacheUpToDate;
    mod({
      ctx: "renderer",
      manifest: { modules: [{ id: "cache-uptodate", options: { moduleId: 80115 } }] },
      fs: fakeFs,
      has: marked3.has,
      mark: marked3.mark,
      log: (id: string, msg: string) => logs3.push(`${id}:${msg}`),
      whenModule: (_id: number, fn: (exp: any) => void) => {
        fn({});
        return true;
      },
    });
    const wrappedOnce =
      marked2.marked.length === 1 &&
      (Ce2.prototype.CheckCacheUpToDate as any).__patchmodBrand === "__patchmodCacheUptoDate";
    return {
      results,
      fsCalls,
      marked: marked.marked,
      firstMarkCount,
      logs,
      hasOrig: typeof (Ce.prototype.CheckCacheUpToDate as any).__patchmodOrig === "function",
      protoBrand: (Ce.prototype.CheckCacheUpToDate as any).__patchmodBrand,
      marked2: marked2.marked,
      logs2,
      wrappedOnce,
      hasOrig2: typeof (Ce2.prototype.CheckCacheUpToDate as any).__patchmodOrig === "function",
      marked3: marked3.marked,
      logs3,
      untouched3: Ce3.prototype.CheckCacheUpToDate === orig3,
    };
  });
});

test("differential: startup-cache request handling and key invalidation", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  return (async () => {
    const oracle = await runStartupCacheScenario(loadOracle("startup-cache"));
    const fresh = await runStartupCacheScenario(loadNew("startup-cache"));
    assert.deepEqual(fresh, oracle, "differential mismatch for startup-cache");
  })();
});

async function runStartupCacheScenario(mod: any): Promise<any> {
  let mtime = 999;
  let statMode: "asar" | "local" | "throw" = "asar";
  const fakeFs: any = {
    statSync(p: string) {
      if (statMode === "throw") throw new Error("statfail");
      if (statMode === "asar" && p.includes("app.asar")) return { size: 100, mtimeMs: mtime };
      if (statMode === "local" && p.includes("LocalData")) return { size: 200, mtimeMs: mtime };
      throw new Error("ENOENT " + p);
    },
  };
  let registered: ((handler: any) => any) | null = null;
  const marked = makeMarked();
  const logs: string[] = [];
  const api: any = {
    ctx: "main",
    fs: fakeFs,
    path: require("node:path"),
    resourcesPath: "/res",
    localDataDir: "/res/LocalData",
    has: marked.has,
    mark: marked.mark,
    log: (id: string, msg: string) => logs.push(`${id}:${msg}`),
    onProtocolWrap: (fn: (handler: any) => any) => {
      registered = fn;
    },
  };
  mod(api);
  const wrapped = registered!(async (req: any) => req.__handler(req));
  let calls = 0;
  const mkHandler =
    (body: string, status = 200, headers: any = { "Content-Type": "text/javascript" }): any =>
    async (): Promise<any> => {
      calls++;
      return new Response(body + calls, { status, headers });
    };
  const h1 = mkHandler("BODY");
  // We pass handler separately via a per-request marker so wrapper can call it.
  const call = async (label: string, h: any, request: any): Promise<any> => {
    const before = calls;
    try {
      const reqObj = Object.assign({}, request, { __handler: h });
      const resp = await wrapped(reqObj);
      const text = await resp.text();
      return {
        label,
        status: resp.status,
        text,
        delta: calls - before,
        ct: resp.headers.get("content-type"),
      };
    } catch (err: any) {
      return { label, err: String(err && err.message), delta: calls - before };
    }
  };
  const out: any[] = [];
  out.push(await call("first", h1, { url: "app://./js/x.js", method: "GET" }));
  out.push(await call("cached", h1, { url: "app://./js/x.js", method: "GET" }));
  out.push(await call("encoded", h1, { url: "app://./js/%78.js", method: "GET" }));
  mtime = 1000;
  out.push(await call("mtime-change", h1, { url: "app://./js/x.js", method: "GET" }));
  statMode = "throw";
  out.push(await call("stat-throw", h1, { url: "app://./js/x.js", method: "GET" }));
  statMode = "asar";
  out.push(await call("post", h1, { url: "app://./js/x.js", method: "POST" }));
  out.push(await call("no-method", h1, { url: "app://./js/x.js" }));
  out.push(await call("bad-url", h1, { url: ":::bad:::", method: "GET" }));
  const h500 = mkHandler("ERR", 500);
  out.push(await call("500-first", h500, { url: "app://./js/y.js", method: "GET" }));
  out.push(await call("500-second", h500, { url: "app://./js/y.js", method: "GET" }));
  const h200 = mkHandler("OK", 200, { "Content-Type": "text/plain", "X-Test": "1" });
  out.push(await call("header-first", h200, { url: "app://./js/z.js", method: "GET" }));
  out.push(await call("header-cached", h200, { url: "app://./js/z.js", method: "GET" }));
  statMode = "local";
  mtime = 555;
  const hLocal = mkHandler("LOCAL");
  out.push(
    await call("local-first", hLocal, { url: "app://./StreamingAssets/webgl/x.js", method: "GET" }),
  );
  out.push(
    await call("local-cached", hLocal, {
      url: "app://./StreamingAssets/webgl/x.js",
      method: "GET",
    }),
  );
  statMode = "throw";
  out.push(await call("no-candidate-key", hLocal, { url: "app://./other/x.js", method: "GET" }));
  statMode = "asar";
  // Handler throw path.
  const hThrow = async (): Promise<any> => {
    calls++;
    throw new Error("handler-boom");
  };
  out.push(await call("handler-throw", hThrow, { url: "app://./js/t.js", method: "GET" }));
  // Missing onProtocolWrap and context guards.
  const marked2 = makeMarked();
  let registered2 = false;
  mod({
    ...api,
    ctx: "renderer",
    has: marked2.has,
    mark: marked2.mark,
    onProtocolWrap: () => {
      registered2 = true;
    },
  });
  mod({ ...api, has: marked2.has, mark: marked2.mark, onProtocolWrap: undefined });
  return {
    out,
    marked: marked.marked,
    logs,
    marked2: marked2.marked,
    registered2,
    registeredFn: typeof registered,
  };
}

test("differential: read-probe dormant and enabled counters", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  const realFs = require("node:fs") as typeof import("node:fs");
  const pathMod = require("node:path") as typeof import("node:path");
  const savedEnv = { TEMP: process.env.TEMP, TMP: process.env.TMP, TMPDIR: process.env.TMPDIR };
  try {
    diffRun("read-probe", (mod) => {
      const prevEnv = { TEMP: process.env.TEMP, TMP: process.env.TMP, TMPDIR: process.env.TMPDIR };
      const tmp = mkdtempSync(join(tmpdir(), "craftland-diff-probe-"));
      process.env.TEMP = tmp;
      process.env.TMP = tmp;
      process.env.TMPDIR = tmp;
      try {
        const modulesDir = join(tmp, "mods");
        mkdirSync(join(modulesDir, "modules"), { recursive: true });
        const dataFile = join(tmp, "proj", "Assets", "Scripts", "G1.fcg");
        mkdirSync(pathMod.dirname(dataFile), { recursive: true });
        writeFileSync(dataFile, "graph G1 {}\n");
        const markerFile = join(tmp, "fc-read-probe.jsonl");
        const makeFakeFs = (): any => ({
          existsSync: (p: any) => realFs.existsSync(p),
          readFileSync: (p: any, ...args: any[]) => (realFs.readFileSync as any)(p, ...args),
          appendFileSync: (p: any, data: any) => realFs.appendFileSync(p, data),
        });
        const makeApi = (
          ctx: string,
          fs: any,
          m: ReturnType<typeof makeMarked>,
          logs: string[],
        ): any => ({
          ctx,
          fs,
          path: pathMod,
          modulesDir,
          has: m.has,
          mark: m.mark,
          log: (id: string, msg: string) => logs.push(`${id}:${msg}`),
        });

        // Dormant without sentinel.
        const fs1 = makeFakeFs();
        const orig1 = fs1.readFileSync;
        const origEx1 = fs1.existsSync;
        const marked1 = makeMarked();
        const logs1: string[] = [];
        mod(makeApi("renderer", fs1, marked1, logs1));
        const dormant = {
          readSame: fs1.readFileSync === orig1,
          existsSame: fs1.existsSync === origEx1,
          marked: marked1.marked,
          logs: logs1,
          markerExists: existsSync(markerFile),
        };

        // Enabled via modules/read-probe.enabled sentinel.
        writeFileSync(join(modulesDir, "modules", "read-probe.enabled"), "");
        const fs2 = makeFakeFs();
        const marked2 = makeMarked();
        const logs2: string[] = [];
        mod(makeApi("renderer", fs2, marked2, logs2));
        const wrapped = fs2.readFileSync as any;
        const wrappedExists = fs2.existsSync as any;
        const c1 = fs2.readFileSync(dataFile, "utf8");
        const c2 = fs2.readFileSync(Buffer.from(dataFile), "utf8");
        const c3 = fs2.readFileSync(dataFile);
        const readOk =
          c1 === "graph G1 {}\n" && c2 === c1 && c3 instanceof Buffer && c3.toString("utf8") === c1;
        wrappedExists(dataFile);
        wrappedExists(dataFile + ".nope");
        const probeState: any = wrapped.__patchmodReadProbe;
        const counters = {
          totalReads: probeState.totalReads(),
          counts: (Array.from(probeState.counts.entries()) as Array<[any, any]>).map(([k, v]) => [
            String(k),
            v.calls,
            v.bytes,
          ]),
        };
        const markerBefore = readFileSync(markerFile, "utf8").trim().split("\n");
        const installedLine = JSON.parse(markerBefore[0]);
        delete installedLine.ts;
        wrapped.__patchmodReadProbe.flush();
        const lines = readFileSync(markerFile, "utf8").trim().split("\n");
        const flushed = JSON.parse(lines[lines.length - 1]);
        delete flushed.ts;
        // Path prefixes include the unique temp dir name in segment 4 on some
        // systems; normalize the tmp path to keep the comparison stable.
        const tmpSlash = tmp.replace(/\\/g, "/");
        const normalize = (v: any): any =>
          JSON.parse(
            JSON.stringify(v, (_k, val) =>
              typeof val === "string"
                ? val.split(tmp).join("<TMP>").split(tmpSlash).join("<TMP>")
                : val,
            ),
          );
        const enabled = {
          wrapped: wrapped !== undefined,
          readSame: wrapped === orig1,
          brand: wrapped.__patchmodReadProbe !== undefined,
          existsBrand: wrappedExists.__patchmodReadProbe,
          hasOrig: typeof wrapped.__patchmodOrig === "function",
          readOk,
          counters: normalize(counters),
          installed: normalize(installedLine),
          flushed: normalize(flushed),
          marked: marked2.marked,
          logs: normalize(logs2),
          markerLines: lines.length,
        };
        // Context guard: main does nothing.
        const fs3 = makeFakeFs();
        const orig3 = fs3.readFileSync;
        const marked3 = makeMarked();
        mod(makeApi("main", fs3, marked3, []));
        return {
          dormant,
          enabled,
          mainUntouched: fs3.readFileSync === orig3 && marked3.marked.length === 0,
        };
      } finally {
        process.env.TEMP = prevEnv.TEMP;
        process.env.TMP = prevEnv.TMP;
        process.env.TMPDIR = prevEnv.TMPDIR;
        rmSync(tmp, { recursive: true, force: true });
      }
    });
  } finally {
    process.env.TEMP = savedEnv.TEMP;
    process.env.TMP = savedEnv.TMP;
    process.env.TMPDIR = savedEnv.TMPDIR;
  }
});

test("differential: compile-dedupe coalescing, memoization, regen and bypass", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  return (async () => {
    const oracle = await runCompileDedupeScenario(loadOracle("compile-dedupe"));
    const fresh = await runCompileDedupeScenario(loadNew("compile-dedupe"));
    assert.deepEqual(fresh, oracle, "differential mismatch for compile-dedupe");
  })();
});

async function runCompileDedupeScenario(mod: any): Promise<any> {
  const marked = makeMarked();
  const logs: string[] = [];
  const fakeFs: any = { appendFileSync: () => {} };
  let currentKey = "k1";
  const manifest = {
    modules: [
      {
        id: "compile-dedupe",
        options: { hostModuleId: 87188, keyFn: () => currentKey, heartbeatMs: 0, whenTimeoutMs: 5 },
      },
    ],
  };
  class Host {
    calls = 0;
    genCalls = 0;
    delayMs = 15;
    genDelayMs = 0;
    failNext = false;
    events: string[] = [];
    async GenerateEditorLib(): Promise<string> {
      this.genCalls++;
      this.events.push("gen-start");
      await new Promise((r) => setTimeout(r, this.genDelayMs || 0));
      this.events.push("gen-end");
      return "regen-ok";
    }
    async CallCompiler(...args: any[]): Promise<any> {
      this.calls++;
      this.events.push("compile-start");
      await new Promise((r) => setTimeout(r, this.delayMs));
      if (this.failNext) {
        this.failNext = false;
        this.events.push("compile-fail");
        return new Error("spawn failed");
      }
      this.events.push("compile-ok");
      return null;
    }
  }
  const api: any = {
    ctx: "renderer",
    fs: fakeFs,
    path: require("node:path"),
    has: marked.has,
    mark: marked.mark,
    log: (id: string, msg: string) => logs.push(`${id}:${msg}`),
    manifest,
    requireModule: (id: number) => {
      if (id !== 87188) throw new Error("bad id");
      return { Host };
    },
    whenModule: () => false,
  };
  mod(api);
  const h = new Host();
  const out: any[] = [];
  const rs = await Promise.all([h.CallCompiler(), h.CallCompiler(), h.CallCompiler()]);
  out.push({ label: "coalesce", results: rs, calls: h.calls });
  out.push({ label: "memo", result: await h.CallCompiler(), calls: h.calls });
  currentKey = "k2";
  out.push({ label: "key-change", result: await h.CallCompiler(), calls: h.calls });

  // Regen wait ordering.
  h.genDelayMs = 60;
  h.calls = 0;
  currentKey = "k3";
  h.events = [];
  const genP = h.GenerateEditorLib();
  const callP = h.CallCompiler();
  await new Promise((r) => setTimeout(r, 10));
  out.push({ label: "regen-mid", calls: h.calls, events: h.events.slice() });
  await genP;
  await callP;
  out.push({ label: "regen-done", calls: h.calls, events: h.events.slice() });

  // Failed result (Error) is not memoized.
  h.failNext = true;
  currentKey = "k4";
  h.calls = 0;
  const rf = await h.CallCompiler();
  const rr = await h.CallCompiler();
  out.push({
    label: "failure",
    calls: h.calls,
    firstError: rf instanceof Error,
    secondOk: rr === null,
  });

  // Strict preview bypasses memoization only for the two pinned projects.
  for (const project of ["PlantsVsZombiesFCC", "DigAPet", "Other"]) {
    const hs = new Host();
    hs.delayMs = 0;
    currentKey = "strict-" + project;
    const cwd = "D:\\Craftland Projects\\" + project;
    const env: any = { FCC_BUILD_KIND: "preview", FCC_PHASE310_ONLY: "1" };
    await hs.CallCompiler("fccompile_external.exe", ["-g"], { cwd, env });
    await hs.CallCompiler("fccompile_external.exe", ["-g"], { cwd, env });
    const previewCalls = hs.calls;
    env.FCC_BUILD_KIND = "publish";
    await hs.CallCompiler("fccompile_external.exe", ["-g", "-c"], { cwd, env });
    await hs.CallCompiler("fccompile_external.exe", ["-g", "-c"], { cwd, env });
    out.push({ label: "strict-" + project, previewCalls, publishCalls: hs.calls });
  }
  // Direct -c flag and build kind bypass.
  {
    const hb = new Host();
    hb.delayMs = 0;
    currentKey = "bypass-c";
    await hb.CallCompiler("x", ["-c"]);
    await hb.CallCompiler("x", ["-c"]);
    await hb.CallCompiler("x", ["-g"], { env: { FCC_BUILD_KIND: "build" } });
    await hb.CallCompiler("x", ["-g"], { env: { FCC_BUILD_KIND: "build" } });
    await hb.CallCompiler("x", ["-g"], { env: { FCC_BUILD_KIND: "preview" } });
    await hb.CallCompiler("x", ["-g"], { env: { FCC_BUILD_KIND: "preview" } });
    out.push({ label: "bypass-kinds", calls: hb.calls });
  }

  // DI container path: pre-registered and deferred registration.
  const diOut: any[] = [];
  function makeDi(HostClass: any, mode: "pre" | "post"): any {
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
    const m = makeMarked();
    const api2: any = {
      ctx: "renderer",
      fs: fakeFs,
      path: require("node:path"),
      has: m.has,
      mark: m.mark,
      log: () => {},
      manifest: {
        modules: [
          {
            id: "compile-dedupe",
            options: { hostModuleId: 87188, keyFn: () => "di-key", heartbeatMs: 0 },
          },
        ],
      },
      requireModule: (id: number) => {
        if (id === 32492) return { V: container };
        if (id === 95228) return { j_: token };
        if (id === 71727)
          return {
            f: (name: string) => (name === "reserved.mod.ugclanguage" ? token : function () {}),
          };
        if (id === 87188) return {};
        throw new Error("bad id " + id);
      },
      whenModule: () => false,
    };
    const inst = new HostClass();
    if (mode === "pre") container.Register(token, inst);
    return { api: api2, container, token, inst, marked: m };
  }
  for (const mode of ["pre", "post"] as const) {
    class HostDI {
      calls = 0;
      async CallCompiler(): Promise<any> {
        this.calls++;
        await new Promise((r) => setTimeout(r, 5));
        return null;
      }
    }
    const d = makeDi(HostDI, mode);
    mod(d.api);
    const brandBeforeRegister = (HostDI.prototype.CallCompiler as any).__patchmodDedupe;
    if (mode === "post") d.container.Register(d.token, d.inst);
    const rs2 = await Promise.all([d.inst.CallCompiler(), d.inst.CallCompiler()]);
    const r2 = await d.inst.CallCompiler();
    diOut.push({
      mode,
      brandBeforeRegister,
      calls: d.inst.calls,
      resultsOk: rs2.every((r: any) => r === null) && r2 === null,
      marked: d.marked.marked,
    });
  }

  // Undefined result is treated as failure (not memoized).
  class HostUndef {
    calls = 0;
    async CallCompiler(): Promise<any> {
      this.calls++;
      return undefined;
    }
  }
  const m3 = makeMarked();
  mod({
    ctx: "renderer",
    fs: fakeFs,
    path: require("node:path"),
    has: m3.has,
    mark: m3.mark,
    log: () => {},
    manifest: {
      modules: [
        {
          id: "compile-dedupe",
          options: { hostModuleId: 87188, keyFn: () => "undef", heartbeatMs: 0 },
        },
      ],
    },
    requireModule: () => ({ Host: HostUndef }),
    whenModule: () => false,
  });
  const hu = new HostUndef();
  await hu.CallCompiler();
  await hu.CallCompiler();
  return { out, diOut, marked: marked.marked, undefCalls: hu.calls, undefMarked: m3.marked };
}

test("differential: warn-off console filtering", (t) => {
  if (!HAS_ORACLE) {
    t.skip("oracle modules not available; set FC_PATCHER_ORACLE_MODULES");
    return;
  }
  const realWarn = console.warn;
  try {
    const run = (mod: any): any => {
      const passed: any[][] = [];
      const orig = (...args: any[]): void => {
        passed.push(args);
      };
      console.warn = orig as any;
      const marked = makeMarked();
      mod({ ctx: "renderer", has: marked.has, mark: marked.mark });
      const wrapped = console.warn as any;
      console.warn("Send UpdateResourceByData to Unity", { a: 1 }, "x");
      console.warn("WARNING:", "Send UpdateResourceByData to Unity", "detail");
      console.warn("WARNING", "Send UpdateResourceByData to Unity");
      console.warn("hello", 1);
      console.warn();
      const snapshot = {
        passed,
        marked: marked.marked,
        brand: wrapped.__patchmodWarnOff === true,
        hasOrig: typeof wrapped.__patchmodOrig === "function",
        first: wrapped.__patchmodOrig === orig,
      };
      console.warn = realWarn;
      return snapshot;
    };
    assert.deepEqual(
      run(loadNew("warn-off")),
      run(loadOracle("warn-off")),
      "differential mismatch for warn-off",
    );
  } finally {
    console.warn = realWarn;
  }
});
