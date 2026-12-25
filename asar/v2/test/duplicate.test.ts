import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { applyCatalog } from "../src/apply";
import { openStock } from "../src/stock";
import type { SpecV2 } from "../src/types";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function openDup() {
  const dir = mkdtempSync(join(tmpdir(), "v2dup-"));
  const path = join(dir, "stock.asar");
  writeFileSync(
    path,
    buildSyntheticAsar(
      syntheticFiles({ "js/editorview.abcd1234.js": "dup();dup();" }),
    ),
  );
  return openStock(path);
}

function spec(patch: SpecV2["targets"][number]["patches"][number]): SpecV2 {
  return {
    id: "dup-spec",
    title: "dup",
    risk: "low",
    status: "production",
    targets: [{ selector: { kind: "entry", value: "editorview" }, patches: [patch] }],
  };
}

test("duplicate anchor fails closed and reports both positions", () => {
  const idx = openDup();
  const res = applyCatalog(idx, [spec({ id: "p", find: "dup()", replace: "x()" })]);
  assert.equal(res.errors.length, 1);
  assert.equal(res.errors[0]!.code, "DUPLICATE_ANCHOR");
  assert.equal(res.errors[0]!.matches?.length, 2);
  assert.ok(res.errors[0]!.matches![0]!.offset < res.errors[0]!.matches![1]!.offset);
  assert.ok(res.errors[0]!.matches![0]!.context.includes("dup()"));
});

test("expect all patches every duplicate site", () => {
  const idx = openDup();
  const res = applyCatalog(idx, [
    spec({ id: "p", find: "dup()", replace: "x()", expect: { all: 2 } }),
  ]);
  assert.equal(res.errors.length, 0);
  const out = res.replacements.get("js/editorview.abcd1234.js")!.toString("utf8");
  assert.equal(out, "x();x();");
});

test("scope disambiguation selects exactly one duplicate", () => {
  const dir = mkdtempSync(join(tmpdir(), "v2dup2-"));
  const path = join(dir, "stock.asar");
  writeFileSync(
    path,
    buildSyntheticAsar(
      syntheticFiles({ "js/editorview.abcd1234.js": "FIRST;dup();SECOND;dup();" }),
    ),
  );
  const idx = openStock(path);
  const res = applyCatalog(idx, [
    spec({
      id: "p",
      find: "dup()",
      replace: "x()",
      scope: { afterMarker: "SECOND" },
    }),
  ]);
  assert.equal(res.errors.length, 0);
  const out = res.replacements.get("js/editorview.abcd1234.js")!.toString("utf8");
  assert.equal(out, "FIRST;dup();SECOND;x();");
});
