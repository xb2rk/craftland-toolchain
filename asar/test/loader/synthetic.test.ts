import assert from "node:assert/strict";
import { existsSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

import { buildAsar, extractBlobs, parseAsar } from "../../src/asar/archive";
import { generateSyntheticStock } from "../../src/loader/synthetic";
import { applySpecs } from "../../src/specs/apply";
import { chunkMap, resolveSpecPath } from "../../src/specs/chunk";
import { activeSelection, loadSpecs, selectActive } from "../../src/specs/load";
import { stageCombined } from "../../src/specs/stage";

function writeSpecs(dir: string, files: Record<string, unknown>): void {
  for (const [name, body] of Object.entries(files)) {
    writeFileSync(join(dir, name), typeof body === "string" ? body : JSON.stringify(body));
  }
}

test("generateSyntheticStock builds a stock that the real builder patches", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-synth-"));
  writeSpecs(dir, {
    "demo.spec.json": {
      id: "demo",
      title: "Demo",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replacements: [
            { find: "alphaMarkerOne", replace: "ALPHA", count: 2 },
            { find: "betaMarkerTwo", replace: "BETA", count: 1 },
          ],
        },
        {
          path: "js/b.js",
          replacements: [{ find: "gammaMarker", replace: "GAMMA", count: 1 }],
        },
      ],
    },
  });
  const stock = generateSyntheticStock(dir);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  const all = loadSpecs(dir);
  const applied = applySpecs(all, blobs, { repoRoot: dir });
  const a = applied.replacements.get("js/a.js")?.toString("utf8") ?? "";
  const b = applied.replacements.get("js/b.js")?.toString("utf8") ?? "";
  assert.ok(a.includes("ALPHA") && a.includes("BETA"));
  assert.ok(!a.includes("alphaMarkerOne"));
  assert.ok(b.includes("GAMMA"));
});

test("generateSyntheticStock rejects replace_file entries", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-synth-rf-"));
  writeSpecs(dir, {
    "rf.spec.json": {
      id: "rf",
      title: "t",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replace_file: { source: "x.js", sha256: "00".repeat(32) },
        },
      ],
    },
  });
  assert.throws(() => generateSyntheticStock(dir), /replace_file/);
});

test("generateSyntheticStock resolves chunk:, name: and literal selectors", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-synth-sel-"));
  writeSpecs(dir, {
    "demo.spec.json": {
      id: "demo",
      title: "t",
      risk: "low",
      files: [
        {
          path: "background.js",
          replacements: [{ find: "alphaMarkerOne", replace: "ALPHA", count: 1 }],
        },
        {
          path: "chunk:4311",
          replacements: [{ find: "betaMarkerTwo", replace: "BETA", count: 1 }],
        },
        {
          path: "name:editorview",
          replacements: [{ find: "gammaMarker", replace: "GAMMA", count: 1 }],
        },
      ],
    },
  });
  const stock = generateSyntheticStock(dir);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  const chunks = chunkMap(blobs);
  assert.ok(chunks.size > 0);
  for (const authored of ["background.js", "chunk:4311", "name:editorview"]) {
    const leaf = resolveSpecPath(authored, blobs, chunks);
    assert.ok(blobs.has(leaf), `resolved leaf missing: ${authored} -> ${leaf}`);
    if (authored.startsWith("chunk:")) {
      assert.ok(leaf.startsWith("js/"));
    }
  }
  const all = loadSpecs(dir);
  applySpecs(all, blobs, { repoRoot: dir });
});

test("generateSyntheticStock handles chained finds without inflating counts", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-synth-chain-"));
  writeSpecs(dir, {
    "demo.spec.json": {
      id: "demo",
      title: "t",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replacements: [
            {
              find: "async Compile(e=!1,t=!0){",
              replace: "async __fcAuto(){return this.Compile(!1,!0)}async Compile(e=!1,t=!0){",
              count: 1,
            },
            {
              find: "return this.Compile(!1,!0)}async Compile(e=!1,t=!0){if(this.isCompiling)return Ha.o6;",
              replace: "patched-r16",
              count: 1,
            },
          ],
        },
      ],
    },
  });
  const stock = generateSyntheticStock(dir);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  const all = loadSpecs(dir);
  const applied = applySpecs(all, blobs, { repoRoot: dir });
  const out = applied.replacements.get("js/a.js")?.toString("utf8") ?? "";
  assert.ok(out.includes("patched-r16"));
  assert.ok(out.includes("__fcAuto"));
});

test("generateSyntheticStock honors active.json selection", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-synth-active-"));
  writeSpecs(dir, {
    "selected.spec.json": {
      id: "selected",
      title: "t",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replacements: [{ find: "selectedMarker", replace: "YES", count: 1 }],
        },
      ],
    },
    "inactive.spec.json": {
      id: "inactive",
      title: "t",
      risk: "low",
      files: [
        {
          path: "js/b.js",
          replacements: [{ find: "inactiveMarker", replace: "NO", count: 1 }],
        },
      ],
    },
    "active.json": JSON.stringify({ selected: ["selected"] }),
  });
  const stock = generateSyntheticStock(dir);
  const parsed = parseAsar(stock);
  assert.ok(parsed.leaves.has("js/a.js"));
  assert.equal(parsed.leaves.has("js/b.js"), false);
  const blobs = extractBlobs(parsed, stock);
  const all = loadSpecs(dir);
  const active = activeSelection(dir);
  assert.equal(active.present, true);
  const selected = selectActive(all, active.ids).selected;
  applySpecs(selected, blobs, { repoRoot: dir });
});

test("real catalog active set builds and replays on synthetic stock", () => {
  const specsDir = resolve(__dirname, "..", "..", "..", "specs");
  if (!existsSync(join(specsDir, "active.json"))) {
    return;
  }
  const staging = join(mkdtempSync(join(tmpdir(), "craftland-synth-catalog-")), "staging");
  stageCombined(specsDir, staging);
  const stock = generateSyntheticStock(staging);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  const all = loadSpecs(staging);
  const active = activeSelection(staging);
  const selected = active.present ? selectActive(all, active.ids).selected : all;
  assert.ok(selected.length > 0);
  const applied = applySpecs(selected, blobs, { repoRoot: staging });
  assert.ok(applied.patchedPaths.length > 0);
  const candidate = buildAsar(parsed, blobs, applied.replacements);
  const reparsed = parseAsar(candidate);
  assert.equal(reparsed.leaves.size, parsed.leaves.size);
  const outBlobs = extractBlobs(reparsed, candidate);
  for (const [path, expected] of outBlobs) {
    const want = applied.replacements.get(path) ?? blobs.get(path);
    assert.ok(want && expected.equals(want), `leaf mismatch: ${path}`);
  }
});
