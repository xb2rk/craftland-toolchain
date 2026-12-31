import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

const MODULE_PATH = "../runtime/modules/import-observer.js";
const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));

function freshObserver(): (api: Record<string, unknown>) => void {
  delete require.cache[require.resolve(MODULE_PATH)];
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  return require(MODULE_PATH) as (api: Record<string, unknown>) => void;
}

function makeApi(
  outPath: string,
  exportsById: Record<number, unknown>,
  enabled: boolean,
  modulesDir: string,
) {
  const marked = new Set<string>();
  const realFs = require("node:fs") as typeof import("node:fs");
  const fsProxy = Object.assign({}, realFs);
  return {
    ctx: "renderer",
    fs: fsProxy,
    path: require("node:path") as typeof import("node:path"),
    modulesDir,
    has: (id: string) => marked.has(id),
    mark: (id: string) => {
      marked.add(id);
      return undefined;
    },
    log: (_id: string, _msg: string) => undefined,
    manifest: {
      modules: [
        {
          id: "import-observer",
          options: {
            enabled,
            outPath,
            projectModuleId: 80115,
            metaModuleId: 49618,
            unityModuleId: 93161,
            slowImportMs: 1,
            flushMs: 50,
          },
        },
      ],
    },
    whenModule: (id: number, fn: (m: unknown) => void) => {
      fn(exportsById[id]);
      return true;
    },
  };
}

function makeHosts(fsProxy: Record<string, unknown>) {
  // Fake project lives in a temp dir: Meta.Save writes real .meta files,
  // and hardcoding a developer-machine path breaks on clean CI runners.
  const root = mkdtempSync(join(tmpdir(), "fc-iobs-proj-"));
  const assetsDir = join(root, "Assets");
  mkdirSync(assetsDir, { recursive: true });
  class Meta {
    Save(p: string): void {
      (fsProxy["writeFileSync"] as (a: string, b: string) => void)(p + ".meta", "{}");
    }
  }
  class Unity {
    SetUnityInstance(): void {}
    Message(..._args: unknown[]): void {}
    OnResponse(..._args: unknown[]): void {}
  }
  class Sentry {
    async WrapSpan(_tx: unknown, name: unknown, fn: () => Promise<unknown>): Promise<unknown> {
      return fn();
    }
    async WrapTransaction(name: unknown, fn: () => Promise<unknown>): Promise<unknown> {
      void name;
      return fn();
    }
  }
  class Project {
    projectFolder = root.endsWith("\\") ? root : root + "\\";
    readOnly = false;
    async LoadProject(p: string, o?: { progressCallback?: (v: number) => void }): Promise<unknown> {
      await this.loadProject(p, o);
      await this.loadLastExistingFiles({ progressCallback: o?.progressCallback });
      await this.importFolder(assetsDir);
      await this.importSingle(join(assetsDir, "mesh.fbx"));
      await this.importSingle(join(assetsDir, "pic.png"));
      return null;
    }
    async loadProject(_p: string, _o?: unknown): Promise<void> {
      await delay(5);
    }
    async loadLastExistingFiles(o?: {
      progressCallback?: (v: number, info?: unknown) => void;
    }): Promise<string> {
      // Mirror stock llf progress mapping: ve() occupies 0..0.6, loop 0.6..1.
      o?.progressCallback?.(0.3);
      await delay(15);
      o?.progressCallback?.(0.6);
      await delay(10);
      o?.progressCallback?.(1);
      return "ok";
    }
    async importFolder(_p: string): Promise<void> {
      await delay(3);
    }
    async importSingle(p: string, o?: unknown): Promise<unknown> {
      return this._importSingle(p, o);
    }
    async _importSingle(p: string, _o?: unknown): Promise<{ fileType: string }> {
      await delay(5);
      new Meta().Save(p);
      return { fileType: p.endsWith(".fbx") ? "FBX" : "TEXTURE" };
    }
    async SaveProject(reason?: string): Promise<number> {
      await delay(3);
      void reason;
      return 0;
    }
    loadLibrary(): void {}
    CheckCacheUpToDate(): boolean {
      return true;
    }
    SaveCacheInfo(): void {}
    purgeDeletedFiles(): void {}
  }
  return { Project, Meta, Unity, Sentry };
}

test("import-observer is dormant without sentinel/enable", () => {
  const dir = mkdtempSync(join(tmpdir(), "iobs-off-"));
  const outPath = join(dir, "out.jsonl");
  const fsProxy = Object.assign({}, require("node:fs") as typeof import("node:fs"));
  const { Project, Meta, Unity, Sentry } = makeHosts(fsProxy as Record<string, unknown>);
  void Sentry;
  freshObserver()(
    makeApi(
      outPath,
      { 80115: { J: Project }, 49618: { X: Meta }, 93161: { U: Unity } },
      false,
      dir,
    ),
  );
  assert.equal(existsSync(outPath), false, "dormant observer must not write");
  assert.equal(
    (Project.prototype._importSingle as { __patchmodBrand?: string }).__patchmodBrand,
    undefined,
    "dormant observer must not wrap",
  );
});

test("import-observer times llf split, imports, meta saves and unity messages", async () => {
  const dir = mkdtempSync(join(tmpdir(), "iobs-on-"));
  const outPath = join(dir, "out.jsonl");
  const realFs = require("node:fs") as typeof import("node:fs");
  const fsProxy = Object.assign({}, realFs);
  const { Project, Meta, Unity, Sentry } = makeHosts(fsProxy as Record<string, unknown>);
  const sentryById: Record<number, unknown> = {
    80115: { J: Project },
    49618: { X: Meta },
    93161: { U: Unity },
    85941: { u: Sentry },
  };
  const api = makeApi(outPath, sentryById, true, dir);
  const origWhen = (api as { whenModule: (id: number, fn: (m: unknown) => void) => boolean })
    .whenModule;
  (api as { whenModule: unknown }).whenModule = (id: number, fn: (m: unknown) => void) => {
    if (id === 85941 || id === 32492 || id === 56984) {
      fn(sentryById[id]);
      return true;
    }
    return origWhen(id, fn);
  };
  (api as unknown as { requireModule: unknown }).requireModule = (id: number) => {
    const m = sentryById[id];
    if (m === undefined) throw new Error("no module " + id);
    return m;
  };
  freshObserver()(api);
  assert.ok(
    (Project.prototype._importSingle as { __patchmodBrand?: string }).__patchmodBrand,
    "observer should wrap _importSingle",
  );

  const proj = new Project();
  const unity = new Unity();
  const sentry = new Sentry();
  const spanRes = await sentry.WrapSpan(null, "resourceExport", async () => {
    await delay(12);
    return "span-ok";
  });
  assert.equal(spanRes, "span-ok", "WrapSpan result must pass through untouched");
  const res = await proj.LoadProject("D:\\Craftland Projects\\DigAPet\\main.gproj", {
    progressCallback: () => undefined,
  });
  assert.equal(res, null, "LoadProject result must pass through untouched");
  unity.Message(
    "UpdateResourceByData",
    JSON.stringify({ uuid: "u", name: "m.fbx", type: "Mesh", data: "http://x/m.pvr" }),
  );
  unity.Message("UpdateAssetBundle", "http://x/Client");
  unity.Message(
    "OnRequestMsg",
    JSON.stringify({
      reqId: 7,
      method: "RequestCombineMesh",
      type: 0,
      payload: JSON.stringify({ parent: "p1", objects: ["a", "b"], blacklist: ["x"] }),
    }),
  );
  unity.OnResponse(7, "", "resp");
  await delay(160);

  const lines = readFileSync(outPath, "utf8")
    .trim()
    .split("\n")
    .filter(Boolean)
    .map((l) => JSON.parse(l) as Record<string, unknown>);
  const llf = lines.find((l) => l["type"] === "phase" && l["phase"] === "llf");
  assert.ok(llf, "llf phase event missing");
  assert.ok(Number(llf["veMs"]) >= 10, `veMs=${String(llf["veMs"])}`);
  assert.ok(Number(llf["loopMs"]) >= 5, `loopMs=${String(llf["loopMs"])}`);

  const agg = [...lines].reverse().find((l) => l["type"] === "agg");
  assert.ok(agg, "agg flush on LoadProject end missing");
  const byExt = agg["importByExt"] as Record<string, { count: number; metaSaves: number }>;
  assert.ok(byExt["fbx"] && byExt["fbx"].count >= 1, "fbx import not counted");
  assert.ok(byExt["png"] && byExt["png"].count >= 1, "png import not counted");
  assert.ok(Number(agg["metaSaves"]) >= 2, `metaSaves=${String(agg["metaSaves"])}`);
  const msgs = agg["unityMsgs"] as Record<string, { count: number }>;
  assert.ok(
    (msgs["UpdateResourceByData"]?.count ?? 0) >= 1,
    "unity UpdateResourceByData not counted",
  );
  const slow = lines.flatMap((l) =>
    l["type"] === "agg" && Array.isArray(l["slow"])
      ? (l["slow"] as Array<Record<string, unknown>>)
      : [],
  );
  assert.ok(
    slow.some((s) => s["type"] === "slowImport"),
    "slow import events missing from agg flushes",
  );
  const uReq = lines.find((l) => l["type"] === "unityRequest");
  assert.ok(uReq, "unityRequest event missing");
  assert.equal(uReq["parent"], "p1");
  assert.equal((uReq["objects"] as string[]).length, 2);
  assert.equal((uReq["blacklist"] as string[]).length, 1);
  const uRes = lines.find((l) => l["type"] === "unityResponse");
  assert.ok(uRes, "unityResponse event missing");
  assert.equal(uRes["method"], "RequestCombineMesh");
  assert.ok(Number(uRes["waitMs"]) >= 0, `waitMs=${String(uRes["waitMs"])}`);
  assert.equal(uRes["payloadBytes"], 4);
  await proj.SaveProject("autoSave");
  await delay(120);
  const lines2 = readFileSync(outPath, "utf8")
    .trim()
    .split("\n")
    .filter(Boolean)
    .map((l) => JSON.parse(l) as Record<string, unknown>);
  const saveEv = lines2.find((l) => l["type"] === "saveProject");
  assert.ok(saveEv, "saveProject event missing");
  assert.equal(saveEv["reason"], "autoSave");
  const spanEv = lines.find((l) => l["type"] === "span" && l["name"] === "resourceExport");
  assert.ok(spanEv, "WrapSpan timing event missing");
  assert.ok(Number(spanEv["ms"]) >= 10, `span ms=${String(spanEv["ms"])}`);
  void writeFileSync;
});
