import assert from "node:assert/strict";
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";
import vm from "node:vm";

const DIST_ROOT = resolve(__dirname, "..", "..");
const RUNTIME_ROOT = join(DIST_ROOT, "runtime");
const MAIN_SNIPPET = readFileSync(join(RUNTIME_ROOT, "snippets", "main-loader.js"), "utf8");
const RENDERER_SNIPPET = readFileSync(join(RUNTIME_ROOT, "snippets", "renderer-loader.js"), "utf8");
const REAL_MANIFEST = join(RUNTIME_ROOT, "manifest.json");
const REAL_WARN_OFF = join(RUNTIME_ROOT, "modules", "warn-off.js");

interface ConsoleRecorder {
  calls: { warn: unknown[][]; log: string[]; error: string[] };
  origWarn: (...args: unknown[]) => unknown;
  restore: () => void;
}

function installRecorderConsole(): ConsoleRecorder {
  const saved = { warn: console.warn, log: console.log, error: console.error };
  const calls = { warn: [] as unknown[][], log: [] as string[], error: [] as string[] };
  const origWarn = function (...args: unknown[]): unknown {
    calls.warn.push(args);
    return "orig-warn-ret";
  };
  console.warn = origWarn as typeof console.warn;
  console.log = (...args: unknown[]) => {
    calls.log.push(args.map(String).join(" "));
  };
  console.error = (...args: unknown[]) => {
    calls.error.push(args.map(String).join(" "));
  };
  return {
    calls,
    origWarn,
    restore: () => {
      console.warn = saved.warn;
      console.log = saved.log;
      console.error = saved.error;
    },
  };
}

function cleanGlobals(): void {
  const g = globalThis as any;
  delete g.__patchLoaderMainV2;
  delete g.__patchLoaderRendererV2;
  delete g.__patchWR;
  delete g.webpackChunkFE;
  delete g.__patchmodsDir;
  delete (global as any).require;
  delete (global as any).__dirname;
}

function evalSnippet(code: string, dir: string, filename: string): void {
  const g = global as any;
  g.require = require;
  g.__dirname = dir;
  (globalThis as any).__patchmodsDir = dir;
  vm.runInThisContext(code, { filename });
}

function makeFixture(manifest: unknown, files: Record<string, string> = {}): string {
  const dir = mkdtempSync(join(tmpdir(), "craftland-loader-test-"));
  mkdirSync(join(dir, "modules"), { recursive: true });
  if (manifest) {
    writeFileSync(join(dir, "manifest.json"), JSON.stringify(manifest, null, 2));
  }
  for (const [rel, content] of Object.entries(files)) {
    const dest = join(dir, ...rel.split("/"));
    mkdirSync(join(dest, ".."), { recursive: true });
    writeFileSync(dest, content);
  }
  return dir;
}

function copyRealPatchmods(dir: string): void {
  mkdirSync(join(dir, "modules"), { recursive: true });
  copyFileSync(REAL_MANIFEST, join(dir, "manifest.json"));
  copyFileSync(REAL_WARN_OFF, join(dir, "modules", "warn-off.js"));
}

function makeFakeWr(): any {
  const fakeWr: any = function (id: number) {
    return { id };
  };
  fakeWr.m = {};
  fakeWr.c = {};
  return fakeWr;
}

function logHas(calls: string[], fragment: string): boolean {
  return calls.some((line) => line.includes(fragment));
}

test("warn-off module filters exact and FE-prefixed warnings", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-warn-off-"));
  const src = readFileSync(REAL_WARN_OFF, "utf8");
  const moduleFile = join(dir, "warn-off.js");
  writeFileSync(moduleFile, src);
  const warnOff = require(moduleFile) as (api: unknown) => void;
  const rec = installRecorderConsole();
  try {
    const loaded = new Set<string>();
    const api = {
      ctx: "renderer",
      has: (id: string) => loaded.has(id),
      mark: (id: string) => loaded.add(id),
      origConsole: { warn: rec.origWarn },
    };
    warnOff(api);
    assert.notEqual(console.warn, rec.origWarn);
    assert.equal((console.warn as any).__patchmodWarnOff, true);
    assert.equal(api.has("warn-off"), true);

    const retDrop = console.warn("Send UpdateResourceByData to Unity", "n", "u", "t", "d");
    assert.equal(retDrop, undefined);
    assert.equal(rec.calls.warn.length, 0);

    const retPass = console.warn("something else", 42);
    assert.equal(retPass, "orig-warn-ret");
    assert.equal(rec.calls.warn.length, 1);
    assert.equal(rec.calls.warn[0]?.[1], 42);

    console.warn("Send UpdateResourceByData to Unity!");
    assert.equal(rec.calls.warn.length, 2);

    console.warn("WARNING:", "Send UpdateResourceByData to Unity", "x");
    assert.equal(rec.calls.warn.length, 2);
    console.warn("WARNING:", "Send UpdateResourceByData to Unity!", "x");
    assert.equal(rec.calls.warn.length, 3);

    const wrappedOnce = console.warn;
    warnOff(api);
    assert.equal(console.warn, wrappedOnce);

    const mainApi = {
      ctx: "main",
      has: () => false,
      mark: () => {
        throw new Error("must not mark");
      },
      origConsole: { warn: rec.origWarn },
    };
    warnOff(mainApi);
    assert.equal(console.warn, wrappedOnce);
  } finally {
    rec.restore();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("renderer snippet: capture chunk loads modules before entry, idempotent", () => {
  const dir = makeFixture(null);
  copyRealPatchmods(dir);
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(RENDERER_SNIPPET, dir, "renderer-loader.js");
    const g = globalThis as any;
    assert.equal(Array.isArray(g.webpackChunkFE), true);
    assert.equal(g.webpackChunkFE.length, 1);
    assert.equal(g.webpackChunkFE[0][0][0], 987654);
    assert.equal(typeof g.webpackChunkFE[0][2], "function");
    assert.equal(console.warn, rec.origWarn);

    const fakeWr = makeFakeWr();
    g.webpackChunkFE[0][2](fakeWr);
    assert.equal(g.__patchWR, fakeWr);
    assert.equal(g.__patchLoaderRendererV2.wr, fakeWr);
    assert.equal(g.__patchLoaderRendererV2.has("warn-off"), true);
    assert.equal(g.__patchLoaderRendererV2.stockPackage, "1.20.4813431");
    assert.equal(g.__patchLoaderRendererV2.modulesDir, dir);

    console.warn("Send UpdateResourceByData to Unity", "x");
    assert.equal(rec.calls.warn.length, 0);
    console.warn("keep me");
    assert.equal(rec.calls.warn.length, 1);
    assert.equal(logHas(rec.calls.log, "[patchmod] renderer: ready"), true);

    evalSnippet(RENDERER_SNIPPET, dir, "renderer-loader.js");
    assert.equal(g.webpackChunkFE.length, 1);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("renderer snippet: DISABLE is a kill switch", () => {
  const dir = makeFixture(null);
  copyRealPatchmods(dir);
  writeFileSync(join(dir, "DISABLE"), "");
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(RENDERER_SNIPPET, dir, "renderer-loader.js");
    const g = globalThis as any;
    g.webpackChunkFE[0][2](makeFakeWr());
    assert.equal(console.warn, rec.origWarn);
    console.warn("Send UpdateResourceByData to Unity", "x");
    assert.equal(rec.calls.warn.length, 1);
    assert.equal(logHas(rec.calls.log, "DISABLE"), true);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("renderer snippet: corrupt manifest and missing manifest fall back to stock", () => {
  const corruptDir = makeFixture(null);
  writeFileSync(join(corruptDir, "manifest.json"), "{not json");
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(RENDERER_SNIPPET, corruptDir, "renderer-loader.js");
    const g = globalThis as any;
    g.webpackChunkFE[0][2](makeFakeWr());
    assert.equal(console.warn, rec.origWarn);
    assert.equal(logHas(rec.calls.log, "manifest unparseable"), true);

    const emptyDir = makeFixture(null);
    cleanGlobals();
    rec.calls.log.length = 0;
    evalSnippet(RENDERER_SNIPPET, emptyDir, "renderer-loader.js");
    g.webpackChunkFE[0][2](makeFakeWr());
    assert.equal(logHas(rec.calls.log, "no _patchmods manifest found"), true);
    rmSync(emptyDir, { recursive: true, force: true });
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(corruptDir, { recursive: true, force: true });
  }
});

test("renderer snippet: missing module file is per-module fail-safe", () => {
  const dir = makeFixture({
    version: 1,
    stockPackage: "1.20.4813431",
    modules: [{ id: "warn-off", file: "modules/warn-off.js", contexts: ["renderer"] }],
  });
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(RENDERER_SNIPPET, dir, "renderer-loader.js");
    const g = globalThis as any;
    g.webpackChunkFE[0][2](makeFakeWr());
    assert.equal(console.warn, rec.origWarn);
    assert.equal(logHas(rec.calls.log, "[patchmod] renderer: module warn-off failed"), true);
    assert.equal(g.__patchLoaderRendererV2.has("warn-off"), false);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("renderer snippet: stockPackage is recorded verbatim, not gated at runtime", () => {
  const dir = makeFixture(
    {
      version: 1,
      stockPackage: "9.9.9-mismatch",
      modules: [{ id: "warn-off", file: "modules/warn-off.js", contexts: ["renderer"] }],
    },
    { "modules/warn-off.js": readFileSync(REAL_WARN_OFF, "utf8") },
  );
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(RENDERER_SNIPPET, dir, "renderer-loader.js");
    const g = globalThis as any;
    g.webpackChunkFE[0][2](makeFakeWr());
    assert.equal(g.__patchLoaderRendererV2.stockPackage, "9.9.9-mismatch");
    assert.equal(g.__patchLoaderRendererV2.has("warn-off"), true);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("main snippet: identity wrapProtocol with renderer-only manifest", () => {
  const dir = makeFixture(null);
  copyRealPatchmods(dir);
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(MAIN_SNIPPET, dir, "main-loader.js");
    const g = globalThis as any;
    const api = g.__patchLoaderMainV2;
    assert.ok(api);
    assert.equal(api.ctx, "main");
    const handler = (r: string) => r;
    assert.equal(api.wrapProtocol(handler), handler);
    assert.equal(api.has("warn-off"), false);
    assert.equal(logHas(rec.calls.log, "[patchmod] main: ready"), true);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("main snippet: throwing module is isolated, later modules load, wraps compose", () => {
  const goodSrc =
    "module.exports=function(api){api.onProtocolWrap(function(h){return function(r){return h(r)+'w1>';};});api.onProtocolWrap(function(h){return function(r){return h(r)+'w2>';};});};\n";
  const badSrc = "module.exports=function(){throw new Error('boom-main');};\n";
  const dir = makeFixture(
    {
      version: 1,
      stockPackage: "1.20.4813431",
      modules: [
        { id: "bad-main", file: "modules/bad-main.js", contexts: ["main"] },
        { id: "good-main", file: "modules/good-main.js", contexts: ["main"] },
      ],
    },
    { "modules/bad-main.js": badSrc, "modules/good-main.js": goodSrc },
  );
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(MAIN_SNIPPET, dir, "main-loader.js");
    const api = (globalThis as any).__patchLoaderMainV2;
    assert.equal(api.has("bad-main"), false);
    assert.equal(api.has("good-main"), true);
    const composed = api.wrapProtocol((r: string) => r)("x");
    assert.equal(composed, "xw2>w1>");
    assert.equal(logHas(rec.calls.log, "[patchmod] main: module bad-main failed"), true);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("main snippet: DISABLE leaves wrapProtocol identity", () => {
  const dir = makeFixture(
    {
      version: 1,
      stockPackage: "1.20.4813431",
      modules: [{ id: "good-main", file: "modules/good-main.js", contexts: ["main"] }],
    },
    {
      "modules/good-main.js":
        "module.exports=function(api){api.onProtocolWrap(function(h){return h;});};\n",
      DISABLE: "",
    },
  );
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(MAIN_SNIPPET, dir, "main-loader.js");
    const api = (globalThis as any).__patchLoaderMainV2;
    const handler = (r: string) => r;
    assert.equal(api.has("good-main"), false);
    assert.equal(api.wrapProtocol(handler), handler);
    assert.equal(logHas(rec.calls.log, "DISABLE"), true);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});

test("main snippet: missing manifest stays stock", () => {
  const dir = makeFixture(null);
  const rec = installRecorderConsole();
  try {
    cleanGlobals();
    evalSnippet(MAIN_SNIPPET, dir, "main-loader.js");
    const api = (globalThis as any).__patchLoaderMainV2;
    const handler = (r: string) => r;
    assert.equal(api.wrapProtocol(handler), handler);
    assert.equal(logHas(rec.calls.log, "main: no _patchmods manifest found"), true);
  } finally {
    rec.restore();
    cleanGlobals();
    rmSync(dir, { recursive: true, force: true });
  }
});
