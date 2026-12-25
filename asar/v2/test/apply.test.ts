import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { applyCatalog } from "../src/apply";
import { openStock } from "../src/stock";
import type { SpecV2 } from "../src/types";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function openWith(content: string) {
  const dir = mkdtempSync(join(tmpdir(), "v2app-"));
  const path = join(dir, "stock.asar");
  writeFileSync(
    path,
    buildSyntheticAsar(syntheticFiles({ "js/editorview.abcd1234.js": content })),
  );
  return openStock(path);
}

function mkSpec(id: string, find: string, replace: string, dependsOn?: string[]): SpecV2 {
  return {
    id,
    title: id,
    risk: "low",
    status: "production",
    ...(dependsOn ? { dependsOn } : {}),
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [{ id: `${id}-p`, find, replace }],
      },
    ],
  };
}

test("applyCatalog collects all failing rules instead of stopping at first", () => {
  const idx = openWith("hello();");
  const res = applyCatalog(idx, [
    mkSpec("a-spec", "missing1", "x"),
    mkSpec("b-spec", "missing2", "y"),
    mkSpec("c-spec", "missing3", "z"),
  ]);
  assert.equal(res.errors.length, 3);
  assert.deepEqual(
    res.errors.map((e) => e.specId).sort(),
    ["a-spec", "b-spec", "c-spec"],
  );
});

test("applyCatalog applies chained patches cumulatively in dependency order", () => {
  const idx = openWith("a;");
  const res = applyCatalog(idx, [
    mkSpec("second", "b", "c", ["first"]),
    mkSpec("first", "a", "b"),
  ]);
  assert.equal(res.errors.length, 0);
  assert.equal(res.replacements.get("js/editorview.abcd1234.js")!.toString("utf8"), "c;");
});

test("applyCatalog renders template captures into replacement", () => {
  const idx = openWith('const q=Z.B.Show((0,S.$t)("FE_X"));');
  const spec: SpecV2 = {
    id: "cap",
    title: "cap",
    risk: "low",
    status: "production",
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [
          {
            id: "p",
            template: 'const $v1=$v2.B.Show((0,$v3.$t)("FE_X"))',
            replace: 'const $v1=wrap($v2,$v3)',
          },
        ],
      },
    ],
  };
  const res = applyCatalog(idx, [spec]);
  assert.equal(res.errors.length, 0);
  assert.equal(
    res.replacements.get("js/editorview.abcd1234.js")!.toString("utf8"),
    "const q=wrap(Z,S);",
  );
});
