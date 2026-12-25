import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { findAnchors } from "../src/anchors";
import { applyCatalog } from "../src/apply";
import { run, type CliIO } from "../src/cli";
import { evaluateGates } from "../src/gates";
import { openStock } from "../src/stock";
import type { CatalogV2, SpecV2 } from "../src/types";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function openWith(extra: Record<string, string>) {
  const dir = mkdtempSync(join(tmpdir(), "v2fix-"));
  const path = join(dir, "stock.asar");
  writeFileSync(path, buildSyntheticAsar(syntheticFiles(extra)));
  return openStock(path);
}

function captureIo(): CliIO & { out: string[]; err: string[] } {
  const out: string[] = [];
  const err: string[] = [];
  return { out, err, stdout: (l) => out.push(l), stderr: (l) => err.push(l) };
}

test("scope.method that no longer exists fails closed (no whole-leaf widening)", () => {
  const idx = openWith({ "js/editorview.abcd1234.js": "dup();" });
  const matches = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    find: "dup();",
    replace: "x",
    scope: { method: "RenamedAway" },
  });
  assert.equal(matches.length, 0);
});

test("template capture rejects keyword captures", () => {
  const idx = openWith({
    "js/editorview.abcd1234.js": "let returnValue=1;",
  });
  const matches = findAnchors(idx, "js/editorview.abcd1234.js", {
    id: "t",
    template: "let $v1=1",
    replace: "let x=1",
  });
  assert.equal(matches.length, 1); // returnValue is a valid identifier, not keyword
  const idx2 = openWith({ "js/editorview.abcd1234.js": "let new=1;" });
  const m2 = findAnchors(idx2, "js/editorview.abcd1234.js", {
    id: "t",
    template: "let $v1=1",
    replace: "let x=1",
  });
  assert.equal(m2.length, 0);
});

test("publishLabelChain AST proof fails when FCC_BUILD_KIND is only a dead literal", () => {
  const goodCode =
    "class X{async Export(e,t,fcMode='build'){const i=r.V.Get(a);n=await i.CompileForBuild(e,t,fcMode)}}" +
    "class E{async CompileInternal(e=!1,t=!1,fcMode='editor'){try{await this.GenerateEditorLib(fcMode)}catch(b){}" +
    "_={cwd:x,...(c?{env:{...process.env,FCC_BUILD_KIND:fcMode}}:{})};m=await this.CallCompiler(s,h,_,out)}}";
  const deadCode =
    'const s="FCC_BUILD_KIND fcBuildMode GenerateEditorLib(fcMode";class E{async CompileInternal(e=!1,t=!1){_={cwd:x};m=await this.CallCompiler(s,h,_,out)}}';
  for (const [code, shouldPass] of [
    [goodCode, true],
    [deadCode, false],
  ] as const) {
    const idx = openWith({ "js/editorview.abcd1234.js": "MARKER" });
    const spec: SpecV2 = {
      id: "publish-route",
      title: "pr",
      risk: "medium",
      status: "production",
      targets: [
        {
          selector: { kind: "entry", value: "editorview" },
          patches: [{ id: "p", find: "MARKER", replace: code }],
        },
      ],
      invariants: ["publishLabelChain"],
    };
    const catalog: CatalogV2 = {
      schemaVersion: 2,
      baselineId: "x",
      selection: ["publish-route"],
      denyList: [],
      specs: [spec],
      dispositions: [],
    };
    const res = applyCatalog(idx, [spec]);
    const problems = evaluateGates(catalog, idx, res, [spec]);
    const chainProblems = problems.filter(
      (p) => p.code === "INVARIANT" && p.message.includes("publishLabelChain"),
    );
    assert.equal(chainProblems.length === 0, shouldPass, code.slice(0, 60));
  }
});

test("dupscan-lite flags exact find duplicated in an unpatched leaf, disposition suppresses", () => {
  const idx = openWith({
    "js/editorview.abcd1234.js": "dup();",
    "js/gameview.728cafe0.js": "dup();",
  });
  const spec: SpecV2 = {
    id: "dup-spec",
    title: "d",
    risk: "low",
    status: "production",
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [{ id: "p", find: "dup();", replace: "x();" }],
      },
    ],
  };
  const base: CatalogV2 = {
    schemaVersion: 2,
    baselineId: "x",
    selection: ["dup-spec"],
    denyList: [],
    specs: [spec],
    dispositions: [],
  };
  const res = applyCatalog(idx, [spec]);
  const problems = evaluateGates(base, idx, res, [spec]);
  assert.ok(
    problems.some((p) => p.code === "DUPLICATE_CANDIDATE"),
    JSON.stringify(problems),
  );
  const withDisp: CatalogV2 = {
    ...base,
    dispositions: [
      {
        baselineId: idx.baselineId,
        kind: "dupscan",
        specId: "dup-spec",
        patchId: "p",
        leaf: "js/gameview.728cafe0.js",
        reason: "test",
      },
    ],
  };
  const ok = evaluateGates(withDisp, idx, res, [spec]).filter(
    (p) => p.code === "DUPLICATE_CANDIDATE",
  );
  assert.equal(ok.length, 0);
});

test("ambiguous entry stem across HTML files fails closed in openStock", () => {
  const dir = mkdtempSync(join(tmpdir(), "v2amb-"));
  const path = join(dir, "stock.asar");
  const files = syntheticFiles({
    "a.html": '<script src="app://./js/editorview.aaaa1111.js"></script>',
    "b.html": '<script src="app://./js/editorview.bbbb2222.js"></script>',
    "js/editorview.aaaa1111.js": "A",
    "js/editorview.bbbb2222.js": "B",
  });
  delete files["editorview.html"];
  writeFileSync(path, buildSyntheticAsar(files));
  assert.throws(() => openStock(path), /ambiguous|editorview/);
});

function cliSetup(spec: SpecV2, extraFiles: Record<string, string> = {}) {
  const dir = mkdtempSync(join(tmpdir(), "v2fixcli-"));
  const stock = join(dir, "stock.asar");
  writeFileSync(
    stock,
    buildSyntheticAsar(syntheticFiles({ "js/editorview.abcd1234.js": "hello();", ...extraFiles })),
  );
  const catDir = join(dir, "catalog");
  mkdirSync(catDir, { recursive: true });
  const catalog: CatalogV2 = {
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
              risk: "medium",
              status: "production",
              targets: [
                {
                  selector: { kind: "entry", value: "editorview" },
                  patches: [{ id: "x", find: "step2();", replace: "step2();" }],
                },
              ],
            } satisfies SpecV2,
          ]),
    ],
    dispositions: [],
  };
  writeFileSync(join(catDir, "catalog.json"), JSON.stringify(catalog));
  return { dir, stock, catDir, catalog };
}

const helloSpec: SpecV2 = {
  id: "publish-route",
  title: "pr",
  risk: "medium",
  status: "production",
  targets: [
    {
      selector: { kind: "entry", value: "editorview" },
      patches: [{ id: "p", find: "hello();", replace: "hello();__ok=1;" }],
    },
  ],
};

test("cli diagnose uses cumulative text: chained patches all MATCH, exit 0", () => {
  const chained: SpecV2 = {
    id: "chain",
    title: "c",
    risk: "low",
    status: "production",
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [
          { id: "p1", find: "hello();", replace: "step1();" },
          { id: "p2", find: "step1();", replace: "step2();" },
        ],
      },
    ],
  };
  const { stock, catDir } = cliSetup(chained);
  const io = captureIo();
  const code = run(["diagnose", "--stock", stock, "--catalog", catDir], io);
  assert.equal(code, 0, io.out.join("\n") + io.err.join("\n"));
  assert.ok(io.out.some((l) => l.includes("chain#p2") && l.includes("MATCH")));
});

test("cli rebase writes a diff with changes for drifted patches", () => {
  const { dir, stock, catDir } = cliSetup(helloSpec);
  // Break the anchor by using a catalog whose find does not exist.
  const catalog = JSON.parse(readFileSync(join(catDir, "catalog.json"), "utf8")) as CatalogV2;
  catalog.specs[0]!.targets[0]!.patches[0]!.find = "gone();";
  writeFileSync(join(catDir, "catalog.json"), JSON.stringify(catalog));
  const out = join(dir, "diff.json");
  const io = captureIo();
  run(["rebase", "--stock", stock, "--catalog", catDir, "--out", out], io);
  assert.ok(existsSync(out));
  const diff = JSON.parse(readFileSync(out, "utf8")) as { changes: Array<{ patchId: string }> };
  assert.ok(Array.isArray(diff.changes));
  assert.ok(diff.changes.some((c) => c.patchId === "p"));
});

test("cli build --only without publish-route fails unless --allow-unlabeled-publish", () => {
  const loaderSpec: SpecV2 = {
    id: "loader",
    title: "l",
    risk: "low",
    status: "production",
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [{ id: "p", find: "hello();", replace: "hello();" }],
      },
    ],
  };
  const { dir, stock, catDir } = cliSetup(loaderSpec);
  const io = captureIo();
  const code = run(
    [
      "build",
      "--stock",
      stock,
      "--catalog",
      catDir,
      "--out",
      join(dir, "c.asar"),
      "--only",
      "loader",
      "--dry-run",
    ],
    io,
  );
  assert.equal(code, 1);
  const io2 = captureIo();
  const code2 = run(
    [
      "build",
      "--stock",
      stock,
      "--catalog",
      catDir,
      "--out",
      join(dir, "c.asar"),
      "--only",
      "loader",
      "--dry-run",
      "--allow-unlabeled-publish",
    ],
    io2,
  );
  assert.equal(code2, 0, io2.err.join("\n"));
});

test("cli build refuses candidate on invariant failure even without --strict", () => {
  const spec: SpecV2 = {
    ...helloSpec,
    targets: [
      {
        selector: { kind: "entry", value: "editorview" },
        patches: [{ id: "p", find: "hello();", replace: "hello();" }],
      },
    ],
    invariants: ["assertContains:__neverPresent"],
  };
  const { dir, stock, catDir } = cliSetup(spec);
  const out = join(dir, "cand.asar");
  const io = captureIo();
  const code = run(["build", "--stock", stock, "--catalog", catDir, "--out", out], io);
  assert.equal(code, 1);
  assert.equal(existsSync(out), false);
});
