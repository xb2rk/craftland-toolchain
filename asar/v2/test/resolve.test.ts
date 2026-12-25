import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { openStock } from "../src/stock";
import { resolveTarget } from "../src/resolve";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function openSynthetic(extra: Record<string, string> = {}) {
  const dir = mkdtempSync(join(tmpdir(), "v2stock-"));
  const path = join(dir, "stock.asar");
  writeFileSync(path, buildSyntheticAsar(syntheticFiles(extra)));
  return openStock(path);
}

test("openStock parses synthetic stock and computes baseline", () => {
  const idx = openSynthetic();
  assert.equal(idx.leaves, 11);
  assert.equal(idx.version, "1.20.4825069");
  assert.match(idx.baselineId, /^[0-9a-f]{16}$/);
  assert.equal(idx.entryMap.get("editorview"), "js/editorview.abcd1234.js");
  assert.equal(idx.chunkMap.get("2650"), "js/common~.21ab5cc3.js");
});

test("resolveTarget resolves entry, chunk, literal and leafPrefix", () => {
  const idx = openSynthetic();
  assert.equal(
    resolveTarget(idx, "s", { kind: "entry", value: "gameview" }),
    "js/gameview.728cafe0.js",
  );
  assert.equal(
    resolveTarget(idx, "s", { kind: "chunk", value: "6867" }),
    "js/common~E.0649a947.js",
  );
  assert.equal(
    resolveTarget(idx, "s", { kind: "literal", value: "background.js" }),
    "background.js",
  );
  assert.equal(
    resolveTarget(idx, "s", { kind: "leafPrefix", value: "common~ED" }),
    "js/common~ED.fd620d38.js",
  );
});

test("resolveTarget throws with candidates on unknown or ambiguous", () => {
  const idx = openSynthetic();
  assert.throws(() => resolveTarget(idx, "s", { kind: "chunk", value: "9999" }), /9999/);
  assert.throws(() => resolveTarget(idx, "s", { kind: "entry", value: "nope" }), /nope/);
  const idx2 = openSynthetic({ "js/common~ED.aaaaaaaa.js": "dup" });
  assert.throws(
    () => resolveTarget(idx2, "s", { kind: "leafPrefix", value: "common~ED" }),
    /common~ED/,
  );
});

test("openStock works on frozen new stock when present", () => {
  const p = join(__dirname, "..", "..", "..", "..", "evidence", "v2", "stock", "app-32d0f0d4.asar");
  const t = test("skip", { skip: !existsSync(p) }, () => {});
  void t;
  if (!existsSync(p)) return;
  const idx = openStock(p);
  assert.equal(idx.leaves, 631);
  assert.equal(idx.entryMap.get("gameview"), "js/gameview.728cafe0.js");
});
