import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { applyCatalog } from "../src/apply";
import { evaluateGates } from "../src/gates";
import { openStock } from "../src/stock";
import type { CatalogV2, SpecV2 } from "../src/types";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function setup(content: string) {
  const dir = mkdtempSync(join(tmpdir(), "v2gate-"));
  const path = join(dir, "stock.asar");
  writeFileSync(path, buildSyntheticAsar(syntheticFiles({ "js/editorview.abcd1234.js": content })));
  return openStock(path);
}

function catalogWith(spec: SpecV2, dispositions: CatalogV2["dispositions"] = []): CatalogV2 {
  return {
    schemaVersion: 2,
    baselineId: "x",
    selection: [spec.id, ...(spec.id === "publish-route" ? [] : ["publish-route"])],
    denyList: [],
    specs: [
      spec,
      ...(spec.id === "publish-route"
        ? []
        : [
            {
              id: "publish-route",
              title: "pr",
              risk: "medium" as const,
              status: "production" as const,
              targets: [
                {
                  selector: { kind: "entry" as const, value: "editorview" },
                  patches: [{ id: "x", find: "zzz", replace: "q" }],
                },
              ],
            },
          ]),
    ],
    dispositions,
  };
}

function specWith(find: string, replace: string, invariants?: string[]): SpecV2 {
  return {
    id: "publish-route",
    title: "pr",
    risk: "medium",
    status: "production",
    targets: [
      { selector: { kind: "entry", value: "editorview" }, patches: [{ id: "p", find, replace }] },
    ],
    invariants,
  };
}

test("syntax:valid invariant fails on broken patched JS", () => {
  const idx = setup("hello();");
  const spec = specWith("hello();", "hello(;", ["syntax:valid"]);
  const res = applyCatalog(idx, [spec]);
  const problems = evaluateGates(catalogWith(spec), idx, res, [spec]);
  assert.ok(
    problems.some((p) => p.code === "SYNTAX"),
    JSON.stringify(problems),
  );
});

test("assertContains invariant passes and fails appropriately", () => {
  const idx = setup("hello();");
  const okSpec = specWith("hello();", "hello();__fcMarker=1;", ["assertContains:__fcMarker"]);
  const okRes = applyCatalog(idx, [okSpec]);
  assert.equal(
    evaluateGates(catalogWith(okSpec), idx, okRes, [okSpec]).filter((p) => p.code === "INVARIANT")
      .length,
    0,
  );
  const badSpec = specWith("hello();", "hello();", ["assertContains:__fcMarker"]);
  const badRes = applyCatalog(idx, [badSpec]);
  assert.ok(
    evaluateGates(catalogWith(badSpec), idx, badRes, [badSpec]).some((p) => p.code === "INVARIANT"),
  );
});

test("publishLabelChain invariant requires AST call-chain proof", () => {
  const idx = setup("compile();");
  const goodCode =
    "class X{async Export(e,t,fcMode='build'){await i.CompileForBuild(e,t,fcMode)}}" +
    "class E{async CompileInternal(e=!1,t=!1,fcMode='editor'){try{await this.GenerateEditorLib(fcMode)}catch(b){}" +
    "_={cwd:x,...(c?{env:{...process.env,FCC_BUILD_KIND:fcMode}}:{})};m=await this.CallCompiler(s,h,_,out)}}";
  const good = specWith("compile();", goodCode, ["publishLabelChain"]);
  const goodRes = applyCatalog(idx, [good]);
  assert.equal(
    evaluateGates(catalogWith(good), idx, goodRes, [good]).filter((p) => p.code === "INVARIANT")
      .length,
    0,
  );
  const bad = specWith("compile();", "compile();", ["publishLabelChain"]);
  const badRes = applyCatalog(idx, [bad]);
  assert.ok(
    evaluateGates(catalogWith(bad), idx, badRes, [bad]).some(
      (p) => p.code === "INVARIANT" && p.message.includes("publishLabelChain"),
    ),
  );
});

test("expired disposition on old baseline does not suppress duplicate on new baseline", () => {
  const idx = setup("dup();dup();");
  const spec = specWith("dup();", "x();");
  const res = applyCatalog(idx, [spec]);
  assert.equal(res.errors[0]!.code, "DUPLICATE_ANCHOR");
  const expired = catalogWith(spec, [
    {
      baselineId: "oldbaseline00000",
      kind: "anchor-duplicate",
      specId: "publish-route",
      patchId: "p",
    },
  ]);
  const problems = evaluateGates(expired, idx, res, [spec]);
  assert.ok(
    problems.some((p) => p.code === "EXPIRED_DISPOSITION"),
    JSON.stringify(problems),
  );
  const current = catalogWith(spec, [
    { baselineId: idx.baselineId, kind: "anchor-duplicate", specId: "publish-route", patchId: "p" },
  ]);
  const okProblems = evaluateGates(current, idx, res, [spec]);
  assert.equal(okProblems.length, 0);
});
