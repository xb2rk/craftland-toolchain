import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import test from "node:test";

import {
  moduleId,
  normalizeModuleFile,
  parseManifest,
  selectModules,
  validateManifest,
} from "../../src/loader/manifest";
import { ManifestError } from "../../src/loader/types";

const RUNTIME_ROOT = resolve(__dirname, "..", "..", "runtime");

test("shipped runtime manifest parses and selects modules by context", () => {
  const manifest = parseManifest(
    readFileSync(join(RUNTIME_ROOT, "manifest.json"), "utf8"),
    "manifest.json",
  );
  assert.equal(manifest.version, 1);
  assert.equal(manifest.stockPackage, "1.20.4813431");
  // startup-cache and freeze-guard retired 2026-12-23 (measured 0 hits
  // and 0.5% hits respectively); see module headers + docs.
  assert.deepEqual(selectModules(manifest, "renderer").map(moduleId), [
    "warn-off",
    "compile-dedupe",
    "read-probe",
    "cache-uptodate",
    "log-method-filters",
  ]);
  assert.deepEqual(selectModules(manifest, "main").map(moduleId), []);
});

test("manifest file paths normalize to posix modules/<name>.js", () => {
  assert.equal(normalizeModuleFile("modules\\a.js"), "modules/a.js");
  const manifest = parseManifest(
    JSON.stringify({
      version: 1,
      modules: [{ file: "modules\\win.js", contexts: ["main"], id: "win" }],
    }),
    "m.json",
  );
  assert.equal(manifest.modules[0]?.file, "modules/win.js");
  assert.equal(moduleId(manifest.modules[0]!), "win");
  assert.equal(moduleId({ file: "modules/win.js", contexts: ["main"] }), "modules/win.js");
});

test("invalid manifests report every structural error", () => {
  const errors = validateManifest({
    version: 0,
    stockPackage: "",
    modules: [
      "nope",
      { file: "../escape.js", contexts: ["renderer"] },
      { file: "elsewhere/a.js", contexts: [] },
      { file: "modules/a.js", contexts: ["bogus"] },
      { file: "modules/a.js", contexts: ["main"], options: [] },
      { id: "dup", file: "modules/b.js", contexts: ["main"] },
      { id: "dup", file: "modules/c.js", contexts: ["main"] },
    ],
  });
  const joined = errors.join("\n");
  assert.match(joined, /version/);
  assert.match(joined, /stockPackage/);
  assert.match(joined, /must be an object/);
  assert.match(joined, /modules\/<name>\.js/);
  assert.match(joined, /non-empty list/);
  assert.match(joined, /unknown context/);
  assert.match(joined, /options/);
  assert.match(joined, /duplicate module id/);
});

test("parseManifest throws ManifestError on bad JSON and bad shape", () => {
  assert.throws(() => parseManifest("{bad", "m.json"), ManifestError);
  assert.throws(() => parseManifest("[]", "m.json"), /top level/);
});
