import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { applyCatalog } from "../src/apply";
import { openStock } from "../src/stock";
import type { SpecV2 } from "../src/types";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

test("catalog applies after leaf rehash, identifier rename and module renumber", () => {
  const files = syntheticFiles();
  // Rehash entry leaf + rename minified identifiers + renumber head module id.
  delete files["js/editorview.abcd1234.js"];
  files["js/editorview.9999aaaa.js"] =
    '(()=>{var e={777:(e,t,a)=>{const zz=QQ.B.Show((0,WW.$t)("FE_40A_B_SETTING_BUILD"));}});';
  files["editorview.html"] = '<script defer src="app://./js/editorview.9999aaaa.js"></script>';

  const dir = mkdtempSync(join(tmpdir(), "v2syn-"));
  const stockPath = join(dir, "stock.asar");
  writeFileSync(stockPath, buildSyntheticAsar(files));
  const index = openStock(stockPath);
  assert.equal(index.entryMap.get("editorview"), "js/editorview.9999aaaa.js");

  const spec: SpecV2 = {
    id: "synth",
    title: "synth",
    risk: "low",
    status: "production",
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [
          {
            id: "p",
            template: 'const $v1=$v2.B.Show((0,$v3.$t)("FE_40A_B_SETTING_BUILD"))',
            replace:
              'const $v1=$v2.B.Show((0,$v3.$t)("FE_40A_B_SETTING_BUILD"),{cancelObject:_cxl})',
          },
        ],
      },
    ],
  };
  const result = applyCatalog(index, [spec]);
  assert.deepEqual(result.errors, []);
  const out = result.replacements.get("js/editorview.9999aaaa.js")!.toString("utf8");
  assert.ok(out.includes("{cancelObject:_cxl}"));
  assert.ok(out.includes("const zz=QQ.B.Show((0,WW.$t)"));
});
