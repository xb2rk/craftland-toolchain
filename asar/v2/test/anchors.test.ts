import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { findAnchors } from "../src/anchors";
import { openStock } from "../src/stock";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function openWith(extra: Record<string, string>) {
  const dir = mkdtempSync(join(tmpdir(), "v2anch-"));
  const path = join(dir, "stock.asar");
  writeFileSync(path, buildSyntheticAsar(syntheticFiles(extra)));
  return openStock(path);
}

test("template captures renamed minified identifiers", () => {
  const idx = openWith({
    "js/editorview.abcd1234.js":
      'const b=X.B.Show((0,u.$t)("FE_40A_B_SETTING_BUILD"));',
  });
  const matches = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    template: 'const $v1=$v2.B.Show((0,$v3.$t)("FE_40A_B_SETTING_BUILD"))',
    replace: "x",
  });
  assert.equal(matches.length, 1);
  assert.deepEqual(matches[0]!.captures, { v1: "b", v2: "X", v3: "u" });
  assert.ok(matches[0]!.offset >= 0 && matches[0]!.end > matches[0]!.offset);
});

test("scope.method limits matches to that AST method", () => {
  const snippet = "const n=this.editorLibGenerator.GenerateSymbolFile();";
  const idx = openWith({
    "js/editorview.abcd1234.js":
      `class A{GenerateSymbolFile(){${snippet}}Other(){${snippet}}}`,
  });
  const all = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    find: snippet,
    replace: "y",
  });
  assert.equal(all.length, 2);
  const scoped = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    find: snippet,
    replace: "y",
    scope: { method: "GenerateSymbolFile" },
  });
  assert.equal(scoped.length, 1);
  assert.ok(scoped[0]!.offset < all[1]!.offset);
});

test("afterMarker/beforeMarker window excludes outside occurrences", () => {
  const idx = openWith({
    "js/editorview.abcd1234.js": "MARK_A;dup();MARK_B;",
  });
  const outside = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    find: "dup()",
    replace: "y",
    scope: { afterMarker: "MARK_B" },
  });
  assert.equal(outside.length, 0);
  const inside = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    find: "dup()",
    replace: "y",
    scope: { afterMarker: "MARK_A", beforeMarker: "MARK_B" },
  });
  assert.equal(inside.length, 1);
});
