import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

// eslint-disable-next-line @typescript-eslint/no-require-imports
const combineTimeoutTrial = require("../runtime/modules/combine-timeout-trial.js") as (
  api: Record<string, unknown>,
) => void;
// eslint-disable-next-line @typescript-eslint/no-require-imports
const realFs = require("node:fs") as typeof import("node:fs");
// eslint-disable-next-line @typescript-eslint/no-require-imports
const realPath = require("node:path") as typeof import("node:path");

const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));

type FakeEntity = {
  _entityId: string;
  position?: { x: number; y: number; z: number };
  rotation?: { x: number; y: number; z: number; w: number };
  scale?: { x: number; y: number; z: number };
  children?: FakeEntity[];
};

function makeCase(spec: {
  sentinel?: boolean;
  hang?: boolean;
  diOnly?: boolean;
  enabledViaOpts?: boolean;
}) {
  const root = mkdtempSync(join(tmpdir(), "fc-combine-trial-"));
  const modsDir = join(root, "mods");
  mkdirSync(modsDir, { recursive: true });
  if (spec.sentinel !== false) writeFileSync(join(modsDir, "combine-timeout-trial.enabled"), "");
  class Scene {
    getCombineBlackList(e: FakeEntity, map: Map<string, FakeEntity>): void {
      map.set(e._entityId, e);
      for (const c of e.children || []) this.getCombineBlackList(c, map);
    }
    async CombineMeshes(_entities: FakeEntity[], _parent: unknown) {
      if (spec.hang) await delay(300);
      else await delay(1);
      return { objects: [{ id: 1 }], blacks: [], warnings: undefined };
    }
  }
  const logPath = join(root, "trial.jsonl");
  const marked = new Set<string>();
  combineTimeoutTrial({
    ctx: "renderer",
    fs: realFs,
    path: realPath,
    modulesDir: modsDir,
    wr: { c: spec.diOnly ? {} : { "999": { exports: { Scene } } } },
    requireModule: spec.diOnly
      ? (id: number) => {
          if (id === 32492)
            return { V: { Get: (t: unknown) => (t === "tok" ? new Scene() : null) } };
          if (id === 79392) return { Ev: "tok" };
          throw new Error("bad id " + id);
        }
      : undefined,
    has: (id: string) => marked.has(id),
    mark: (id: string) => marked.add(id),
    log: () => undefined,
    manifest: {
      modules: [
        {
          id: "combine-timeout-trial",
          options: {
            timeoutMs: 40,
            logPath,
            ...(spec.enabledViaOpts ? { enabled: true } : {}),
          },
        },
      ],
    },
  });
  const readLog = () => {
    try {
      return readFileSync(logPath, "utf8");
    } catch {
      return "";
    }
  };
  return { Scene, readLog };
}

const child: FakeEntity = { _entityId: "c1", children: [] };
const obj: FakeEntity = {
  _entityId: "o1",
  position: { x: 1, y: 2, z: 3 },
  rotation: { x: 0, y: 0, z: 0, w: 1 },
  scale: { x: 1, y: 1, z: 1 },
  children: [child],
};

test("combine trial stays dormant without sentinel", async () => {
  const { Scene } = makeCase({ sentinel: false });
  const branded = (Scene.prototype.CombineMeshes as { __patchmodCombineTrial?: boolean })
    .__patchmodCombineTrial;
  assert.equal(branded, undefined);
  const r = await new Scene().CombineMeshes([obj], { _entityId: "p1" });
  assert.equal(r.objects.length, 1);
});

test("combine trial passes through fast results and logs ok", async () => {
  const { Scene, readLog } = makeCase({});
  const branded = (Scene.prototype.CombineMeshes as { __patchmodCombineTrial?: boolean })
    .__patchmodCombineTrial;
  assert.equal(branded, true);
  const r = await new Scene().CombineMeshes([obj], { _entityId: "p1" });
  assert.equal(r.objects.length, 1);
  assert.ok(readLog().includes('"event":"installed"'));
  assert.ok(readLog().includes('"event":"ok"'));
});

test("combine trial binds via DI when wr cache has no class", async () => {
  const { Scene, readLog } = makeCase({ diOnly: true });
  const branded = (Scene.prototype.CombineMeshes as { __patchmodCombineTrial?: boolean })
    .__patchmodCombineTrial;
  assert.equal(branded, true);
  assert.ok(readLog().includes('"via":"di"'));
  const r = await new Scene().CombineMeshes([obj], { _entityId: "p1" });
  assert.equal(r.objects.length, 1);
});

test("combine trial activates via manifest opts.enabled without sentinel", async () => {
  const { Scene } = makeCase({ sentinel: false, enabledViaOpts: true });
  const branded = (Scene.prototype.CombineMeshes as { __patchmodCombineTrial?: boolean })
    .__patchmodCombineTrial;
  assert.equal(branded, true);
});

test("combine trial falls back to blacklist entities on timeout", async () => {
  const { Scene, readLog } = makeCase({ hang: true });
  const r = await new Scene().CombineMeshes([obj], { _entityId: "p1" });
  assert.equal(r.objects.length, 0);
  assert.equal(r.blacks.length, 2);
  assert.deepEqual(r.blacks.map((b: { entityId: string }) => b.entityId).sort(), ["c1", "o1"]);
  assert.ok(readLog().includes('"event":"timeout"'));
});
