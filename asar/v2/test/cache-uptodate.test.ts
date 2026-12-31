import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

// eslint-disable-next-line @typescript-eslint/no-require-imports
const cacheUpToDate = require("../runtime/modules/cache-uptodate.js") as (
  api: Record<string, unknown>,
) => void;
// eslint-disable-next-line @typescript-eslint/no-require-imports
const realFs = require("node:fs") as typeof import("node:fs");
// eslint-disable-next-line @typescript-eslint/no-require-imports
const realPath = require("node:path") as typeof import("node:path");

type Meta = { fileId: string; __infoMd5?: string };

function makeCase(spec: {
  filesOverride?: unknown;
  snapPath?: "match" | "mismatch" | "omit";
  sourceNewer?: boolean;
  writeOutput?: boolean;
  outputContent?: string;
}) {
  const root = mkdtempSync(join(tmpdir(), "fc-cache-uptodate-"));
  const srcRel = join("Assets", "a.fbx");
  const srcAbs = join(root, srcRel);
  mkdirSync(join(root, "Assets"), { recursive: true });
  writeFileSync(srcAbs, "source-bytes");
  const fileId = "fid1";
  const outRel = "\\Common\\" + fileId + "\\out.bin";
  const outAbs = join(root, "Cache", fileId, "Common", fileId, "out.bin");
  if (spec.writeOutput !== false) {
    mkdirSync(join(root, "Cache", fileId, "Common", fileId), { recursive: true });
    writeFileSync(outAbs, spec.outputContent ?? "output-bytes");
  }
  const snap: Record<string, unknown> = {
    infoMd5: "md5snap",
    files: spec.filesOverride ?? [{ path: outRel, infoMd5: "outmd5" }],
  };
  if ((spec.snapPath ?? "match") === "match") snap.path = srcAbs;
  else if (spec.snapPath === "mismatch") snap.path = join(root, "Assets", "other.fbx");
  const infoAbs = join(root, "Cache", fileId + ".info");
  mkdirSync(join(root, "Cache"), { recursive: true });
  writeFileSync(infoAbs, JSON.stringify(snap));
  const older = new Date("2020-01-01T00:00:00Z");
  const newer = new Date("2021-01-01T00:00:00Z");
  if (spec.sourceNewer) {
    utimesSync(infoAbs, older, older);
    utimesSync(srcAbs, newer, newer);
  } else {
    utimesSync(srcAbs, older, older);
    utimesSync(infoAbs, newer, newer);
  }
  let origCalls = 0;
  class Host {
    projectFolder = root + "\\";
    GetFullPath(e: string): string {
      return join(root, e);
    }
    CheckCacheUpToDate(_e: string, _t: Meta): boolean {
      origCalls++;
      return false;
    }
  }
  const marked = new Set<string>();
  cacheUpToDate({
    ctx: "renderer",
    fs: realFs,
    path: realPath,
    has: (id: string) => marked.has(id),
    mark: (id: string) => marked.add(id),
    log: () => undefined,
    manifest: { modules: [{ id: "cache-uptodate", options: { moduleId: 80115 } }] },
    requireModule: () => ({ Host }),
  });
  return { inst: new Host(), origCalls: () => origCalls };
}

test("cache-uptodate fast path hits fresh snapshot and adopts infoMd5", () => {
  const { inst, origCalls } = makeCase({});
  const meta: Meta = { fileId: "fid1" };
  const res = inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta);
  assert.equal(res, true);
  assert.equal(meta.__infoMd5, "md5snap");
  assert.equal(origCalls(), 0);
});

test("cache-uptodate falls through on empty snapshot files list", () => {
  const { inst, origCalls } = makeCase({ filesOverride: [] });
  const meta: Meta = { fileId: "fid1" };
  assert.equal(inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta), false);
  assert.equal(origCalls(), 1);
});

test("cache-uptodate falls through on zero-byte output", () => {
  const { inst, origCalls } = makeCase({ outputContent: "" });
  const meta: Meta = { fileId: "fid1" };
  assert.equal(inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta), false);
  assert.equal(origCalls(), 1);
});

test("cache-uptodate falls through on snapshot path mismatch", () => {
  const { inst, origCalls } = makeCase({ snapPath: "mismatch" });
  const meta: Meta = { fileId: "fid1" };
  assert.equal(inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta), false);
  assert.equal(origCalls(), 1);
});

test("cache-uptodate still hits when snapshot has no recorded path", () => {
  const { inst, origCalls } = makeCase({ snapPath: "omit" });
  const meta: Meta = { fileId: "fid1" };
  assert.equal(inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta), true);
  assert.equal(origCalls(), 0);
});

test("cache-uptodate falls through when source is newer than snapshot", () => {
  const { inst, origCalls } = makeCase({ sourceNewer: true });
  const meta: Meta = { fileId: "fid1" };
  assert.equal(inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta), false);
  assert.equal(origCalls(), 1);
});

test("cache-uptodate falls through when output is missing", () => {
  const { inst, origCalls } = makeCase({ writeOutput: false });
  const meta: Meta = { fileId: "fid1" };
  assert.equal(inst.CheckCacheUpToDate(join("Assets", "a.fbx"), meta), false);
  assert.equal(origCalls(), 1);
});
