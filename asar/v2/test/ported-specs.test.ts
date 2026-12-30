import assert from "node:assert/strict";
import { existsSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { applyCatalog } from "../src/apply";
import { loadCatalog } from "../src/catalog";
import { run, type CliIO } from "../src/cli";
import { openStock } from "../src/stock";

const repoRoot = join(__dirname, "..", "..", "..", "..");
const catalogDir = join(repoRoot, "asar", "v2", "catalog");
const stocks = {
  new: join(repoRoot, "evidence", "v2", "stock", "app-32d0f0d4.asar"),
  old: join(repoRoot, "evidence", "v2", "stock", "app-50f8678c.asar"),
};
const PORTED = [
  "log-noise",
  "no-throttle",
  "project-create-refresh",
  "bus-else-parallel",
  "mesh-parallel",
  "pvr-parallel",
  "mesh2collider-parallel",
  "ui-gameview-fullscreen-btn",
  "ui-publish-minimize",
  "ui-autosave-no-compile",
  "ui-log-panel-perf",
  "ui-asset-search-perf",
  "trial-editorgen-timing",
  "trial-lifecycle-timing",
  "io-fab-cache-skip",
  "io-prepare-persist",
  "io-import-prepass",
  "io-llf-parallel-validate",
  "io-fab-prepare",
  "io-gif-cache-hit",
  "io-library-skip-extract",
];

function captureIo(): CliIO & { out: string[]; err: string[] } {
  const out: string[] = [];
  const err: string[] = [];
  return { out, err, stdout: (l) => out.push(l), stderr: (l) => err.push(l) };
}

test(
  "ported trial specs strict-build individually on both frozen baselines",
  { skip: !existsSync(stocks.new) || !existsSync(stocks.old) },
  () => {
    const dir = mkdtempSync(join(tmpdir(), "v2port-"));
    for (const stockPath of [stocks.new, stocks.old]) {
      for (const id of PORTED) {
        const io = captureIo();
        const code = run(
          [
            "build",
            "--stock",
            stockPath,
            "--catalog",
            catalogDir,
            "--out",
            join(dir, "cand.asar"),
            "--only",
            id,
            "--allow-unlabeled-publish",
            "--dry-run",
            "--strict",
          ],
          io,
        );
        assert.equal(code, 0, `${id} on ${stockPath}: ${io.err.join("\n")}`);
      }
    }
  },
);

test(
  "mesh2collider gameview rewrite preserves non-mesh cases and bounded parallelism",
  { skip: !existsSync(stocks.new) },
  () => {
    const catalog = loadCatalog(catalogDir);
    const spec = catalog.specs.find((s) => s.id === "mesh2collider-parallel")!;
    const index = openStock(stocks.new);
    const result = applyCatalog(index, [spec], {
      runtimeDir: join(repoRoot, "asar", "v2", "runtime"),
    });
    assert.deepEqual(result.errors, []);
    const leaf = index.entryMap.get("gameview")!;
    const out = result.replacements.get(leaf)!.toString("utf8");
    assert.ok(out.includes("Promise.all([0,1,2,3]"));
    assert.ok(out.includes("_entries"));
    // Non-mesh switch cases survive in the second sequential loop.
    assert.ok(out.includes('case".sk"'));
    assert.ok(out.includes('case".Anim"'));
    assert.ok(out.includes("l.Meshes.push(_en)"));
  },
);

test("pvr-parallel catalog has no chunk:2650 target (upstream tt() already parallelizes it)", () => {
  const catalog = loadCatalog(catalogDir);
  const spec = catalog.specs.find((s) => s.id === "pvr-parallel")!;
  assert.deepEqual(
    spec.targets.map((t) => t.selector.value),
    ["1370"],
  );
});
