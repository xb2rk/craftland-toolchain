import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { atlasFiles, rendererMethods, textureFiles } from "../src/benchmarkAssetIO";

test("rendererMethods extracts the profiled texture code sections", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-bench-"));
  try {
    const js = join(dir, "js");
    mkdirSync(js);
    writeFileSync(
      join(js, "common~.abcd1234.js"),
      [
        "prefix",
        "async pacTexture(e,t,fc,probe){ return 'texture'; }",
        "async pacAudio(){ return 'audio'; }",
        "middle",
        "loadPacItemInternal(e,t,i,a,fcBytes){ if (FCC_TEXTURE_READ_PROFILE) return fcBytes; }",
        "Prepare(e,t,i,a){ return 1; }",
        "suffix",
      ].join("\n"),
    );
    const code = rendererMethods(dir);
    assert.ok(code.includes("async pacTexture"));
    assert.ok(code.includes("loadPacItemInternal"));
    assert.ok(code.includes("FCC_TEXTURE_READ_PROFILE"));
    assert.equal(code.includes("async pacAudio"), false);
    assert.equal(code.includes("Prepare(e,t,i,a)"), false);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("textureFiles only keeps complete PVR triples and sorts by bytes", () => {
  const root = mkdtempSync(join(tmpdir(), "craftland-textures-"));
  try {
    const cache = join(root, "Cache");
    for (const [id, size] of [
      ["big", 300],
      ["small", 10],
      ["partial", 200],
    ] as const) {
      for (const platform of ["Android", "Ios", "WebGL"]) {
        const dir = join(cache, id, platform);
        mkdirSync(dir, { recursive: true });
        if (id === "partial" && platform === "WebGL") continue;
        writeFileSync(join(dir, id + ".pvr"), Buffer.alloc(size));
      }
    }
    const groups = textureFiles(root, 2);
    assert.deepEqual(
      groups.map((group) => group.id),
      ["small", "big"],
    );
    assert.deepEqual(
      groups[0]?.files.map((file) => file.endsWith(".pvr")),
      [true, true, true],
    );
    assert.equal(groups[0]?.bytes, 30);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("atlasFiles keeps non-empty pages sorted by descending bytes", () => {
  const root = mkdtempSync(join(tmpdir(), "craftland-atlas-"));
  try {
    const dir = join(root, "Cache", "Atlas");
    for (const [id, size] of [
      ["a", 5],
      ["b", 20],
      ["empty", 0],
    ] as const) {
      mkdirSync(join(dir, id), { recursive: true });
      writeFileSync(join(dir, id, "merged_image.png"), Buffer.alloc(size));
    }
    const files = atlasFiles(root, 2);
    assert.deepEqual(
      files.map((file) => file.bytes),
      [20, 5],
    );
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
