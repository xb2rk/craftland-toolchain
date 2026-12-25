import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

import { DEFAULT_ANCHORS } from "../../src/loader/anchors";
import { generateLoaderSpec, LOADER_SPEC_ID } from "../../src/loader/genSpec";
import { validateManifest } from "../../src/loader/manifest";

const DIST_ROOT = resolve(__dirname, "..", "..");
const RUNTIME_ROOT = join(DIST_ROOT, "runtime");

test("loader spec is generated from the built snippets", () => {
  const logs: string[] = [];
  const generated = generateLoaderSpec({
    runtimeDir: RUNTIME_ROOT,
    log: (line) => logs.push(line),
  });
  assert.equal(generated.spec.id, LOADER_SPEC_ID);
  assert.equal(generated.spec.risk, "medium");
  assert.equal(generated.spec.files.length, DEFAULT_ANCHORS.length);
  assert.equal(logs.length, DEFAULT_ANCHORS.length);
  assert.ok(generated.text.endsWith("\n"));
  const parsed = JSON.parse(generated.text);
  assert.deepEqual(parsed, generated.spec);

  for (let i = 0; i < DEFAULT_ANCHORS.length; i++) {
    const anchor = DEFAULT_ANCHORS[i]!;
    const entry = generated.spec.files[i]!;
    assert.equal(entry.path, anchor.path);
    const rule = entry.replacements?.[0];
    assert.ok(rule);
    assert.equal(rule.find, anchor.find);
    assert.equal(rule.count, 1);
    const snippet = readFileSync(
      join(RUNTIME_ROOT, ...anchor.snippetFile.split("/")),
      "utf8",
    ).trim();
    assert.equal(rule.replace, `${snippet};${anchor.find}`);
  }
  const main = generated.spec.files[0]!.replacements![0]!.replace;
  assert.match(main, /__patchLoaderMainV2/);
  const renderer = generated.spec.files[1]!.replacements![0]!.replace;
  assert.match(renderer, /__patchLoaderRendererV2/);
});

test("generator fails loudly on missing or empty snippets", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-gen-spec-"));
  assert.throws(
    () =>
      generateLoaderSpec({
        runtimeDir: dir,
        anchors: [
          { path: "background.js", find: "x", snippetFile: "snippets/main-loader.js", label: "M1" },
        ],
      }),
    /snippet not found/,
  );
  writeFileSync(join(dir, "empty.js"), "  \n\t\n");
  assert.throws(
    () =>
      generateLoaderSpec({
        runtimeDir: dir,
        anchors: [{ path: "background.js", find: "x", snippetFile: "empty.js", label: "M1" }],
      }),
    /empty snippet/,
  );
});

test("runtime manifest stays valid", () => {
  const manifest = JSON.parse(readFileSync(join(RUNTIME_ROOT, "manifest.json"), "utf8"));
  assert.deepEqual(validateManifest(manifest), []);
});
