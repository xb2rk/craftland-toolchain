import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

import { applySpecs, orderSpecsByDependencies } from "../../src/specs/apply";
import { buildInventoryMarkdown } from "../../src/specs/inventory";
import { chunkMap, resolveSpecPath } from "../../src/specs/chunk";
import { loadAnchorAllowlist, lintAnchors } from "../../src/specs/anchor";
import {
  activeSelection,
  loadSpecs,
  selectActive,
  selectSpecs,
  validateSpecs,
} from "../../src/specs/load";
import { writeTree } from "../support/helpers";

function tempDir(): string {
  return mkdtempSync(join(tmpdir(), "craftland-asar-test-"));
}

test("chunk map and name resolution follow the stock runtime map", () => {
  const runtime = '.u=e=>"js/"+({2650:"common~"}[e]||e)+"."+{2650:"abc123"}[e]+".js"';
  const blobs = new Map<string, Buffer>([
    ["js/runtime.js", Buffer.from(runtime)],
    ["js/common~.abc123.js", Buffer.from("target")],
  ]);
  const chunks = chunkMap(blobs);
  assert.equal(chunks.get("2650"), "js/common~.abc123.js");
  assert.equal(resolveSpecPath("chunk:2650", blobs, chunks), "js/common~.abc123.js");
  assert.equal(resolveSpecPath("name:common~", blobs, chunks), "js/common~.abc123.js");
  assert.equal(resolveSpecPath("js/runtime.js", blobs, chunks), "js/runtime.js");
  assert.throws(() => resolveSpecPath("chunk:9999", blobs, chunks), /unknown chunk/);
});

test("spec loading, active selection and validation", () => {
  const dir = tempDir();
  writeTree(dir, {
    "a.spec.json": JSON.stringify({
      id: "a",
      title: "A",
      risk: "low",
      files: [{ path: "js/a.js", replacements: [{ find: "A", replace: "B", count: 1 }] }],
    }),
    "b.spec.json": JSON.stringify({
      id: "b",
      title: "B",
      risk: "medium",
      files: [{ path: "js/b.js", replacements: [{ find: "C", replace: "D", count: 1 }] }],
    }),
    "active.json": JSON.stringify({ selected: ["b"] }),
  });
  const specs = loadSpecs(dir);
  assert.deepEqual(
    specs.map((spec) => spec.id),
    ["a", "b"],
  );
  assert.deepEqual(activeSelection(dir), { ids: ["b"], present: true });
  assert.deepEqual(
    selectActive(specs, ["b"]).selected.map((spec) => spec.id),
    ["b"],
  );
  assert.deepEqual(
    selectSpecs(specs, [], ["a"]).selected.map((spec) => spec.id),
    ["b"],
  );
  assert.deepEqual(validateSpecs(dir), []);
});

test("invalid spec fields are reported", () => {
  const dir = tempDir();
  writeTree(dir, {
    "bad.spec.json": JSON.stringify({
      id: "bad",
      title: "Bad",
      risk: "low",
      files: [{ path: "js/a.js", replacements: [{ find: "", replace: "x", count: 0 }] }],
    }),
  });
  const errors = validateSpecs(dir);
  assert.ok(errors.some((error) => error.includes("missing or empty 'find'")));
  assert.ok(errors.some((error) => error.includes("count")));
  assert.throws(() => loadSpecs(dir), /missing or empty 'find'/);
});

test("applySpecs applies text rules cumulatively and verifies replace_file pin", () => {
  const dir = tempDir();
  const source = join(dir, "replacement.js");
  writeFileSync(source, "const value = 'replacement';\n");
  const pin = createHash("sha256").update("const value = 'replacement';\n").digest("hex");
  const spec = {
    id: "demo",
    title: "Demo",
    risk: "low",
    files: [
      {
        path: "js/a.js",
        replacements: [
          { find: "alpha", replace: "ALPHA", count: 1 },
          { find: "beta", replace: "BETA", count: 1 },
        ],
      },
      { path: "js/b.js", replace_file: { source: "replacement.js", sha256: pin } },
    ],
  };
  const blobs = new Map<string, Buffer>([
    ["js/a.js", Buffer.from("alpha beta\n")],
    ["js/b.js", Buffer.from("old\n")],
  ]);
  const result = applySpecs([spec], blobs, { repoRoot: dir });
  assert.equal(result.replacements.get("js/a.js")?.toString("utf8"), "ALPHA BETA\n");
  assert.equal(
    result.replacements.get("js/b.js")?.toString("utf8"),
    "const value = 'replacement';\n",
  );
  assert.deepEqual(result.patchedPaths, ["js/a.js", "js/b.js"]);
  assert.equal(result.perSpec[0]?.expected, 2);

  const bad = {
    ...spec,
    files: [
      { path: "js/b.js", replace_file: { source: "replacement.js", sha256: "0".repeat(64) } },
    ],
  };
  assert.throws(() => applySpecs([bad], blobs, { repoRoot: dir }), /sha256 mismatch/);
});

test("anchor lint allows only matching spec/path/hash entries", () => {
  const dir = tempDir();
  writeTree(dir, {
    "anchor-allowlist.json": JSON.stringify({
      entries: [
        {
          specId: "s",
          path: "js/a.js",
          findSha256: createHash("sha256").update("short").digest("hex"),
          reason: "historical anchor",
        },
      ],
    }),
  });
  const allow = loadAnchorAllowlist(dir);
  assert.ok(allow);
  const spec = {
    id: "s",
    title: "S",
    risk: "low",
    files: [
      {
        path: "js/a.js",
        replacements: [
          { find: "short", replace: "x", count: 1 },
          { find: "other", replace: "y", count: 1 },
        ],
      },
    ],
  };
  const issues = lintAnchors([spec], allow);
  assert.equal(issues.length, 1);
  assert.equal(issues[0]?.find, "other");
});

test("recursive catalog loads nested specs, metadata and registry allowlists", () => {
  const dir = tempDir();
  writeTree(dir, {
    "product/ui/a.spec.json": JSON.stringify({
      id: "a",
      title: "A",
      risk: "low",
      status: "production",
      kind: "static-text",
      dependsOn: ["b"],
      evidence: ["docs/example.md"],
      files: [{ path: "js/a.js", replacements: [{ find: "alpha", replace: "A", count: 1 }] }],
    }),
    "trials/probes/b.spec.json": JSON.stringify({
      id: "b",
      title: "B",
      risk: "medium",
      files: [{ path: "js/b.js", replacements: [{ find: "beta", replace: "B", count: 1 }] }],
    }),
    "retired/c.spec.json": JSON.stringify({
      id: "c",
      title: "C",
      risk: "low",
      files: [{ path: "js/c.js", replacements: [{ find: "gamma", replace: "C", count: 1 }] }],
    }),
    "registry/anchor-allowlist.json": JSON.stringify({ entries: [] }),
    "active.json": JSON.stringify({ selected: ["a", "b"] }),
  });
  const specs = loadSpecs(dir);
  assert.deepEqual(
    specs.map((spec) => spec.id),
    ["a", "c", "b"],
  );
  assert.equal(specs[0]?.status, "production");
  assert.deepEqual(specs[0]?.dependsOn, ["b"]);
  assert.deepEqual(loadAnchorAllowlist(dir), []);
  const inventory = buildInventoryMarkdown(dir);
  assert.match(
    inventory,
    /\| a \| production \| yes \| low \| 1 \| product\/ui\/a\.spec\.json \| A \|/,
  );
  assert.match(
    inventory,
    /\| b \| probe \| yes \| medium \| 1 \| trials\/probes\/b\.spec\.json \| B \|/,
  );
  assert.match(inventory, /\| c \| retired \| no \| low \| 1 \| retired\/c\.spec\.json \| C \|/);
});

test("applySpecs honors dependsOn order and rejects missing dependencies", () => {
  const dependent = {
    id: "dependent",
    title: "Dependent",
    risk: "low",
    dependsOn: ["base"],
    files: [
      {
        path: "js/a.js",
        replacements: [{ find: "BASE", replace: "DONE", count: 1 }],
      },
    ],
  };
  const base = {
    id: "base",
    title: "Base",
    risk: "low",
    files: [
      {
        path: "js/a.js",
        replacements: [{ find: "alpha", replace: "BASE", count: 1 }],
      },
    ],
  };
  assert.deepEqual(
    orderSpecsByDependencies([dependent, base]).map((spec) => spec.id),
    ["base", "dependent"],
  );
  const blobs = new Map([["js/a.js", Buffer.from("alpha\n")]]);
  const result = applySpecs([dependent, base], blobs, { repoRoot: tempDir() });
  assert.equal(result.replacements.get("js/a.js")?.toString("utf8"), "DONE\n");
  assert.deepEqual(
    result.perSpec.map((spec) => spec.id),
    ["base", "dependent"],
  );
  assert.throws(
    () => applySpecs([dependent], blobs, { repoRoot: tempDir() }),
    /dependsOn 'base' is not in the selected set/,
  );
});

test("real catalog: publish-route labels Build/Publish; stable IDs are mode-gated", () => {
  const specsDir = resolve(__dirname, "..", "..", "..", "specs");
  const specs = loadSpecs(specsDir);
  const byId = new Map(specs.map((spec) => [spec.id, spec]));
  const route = byId.get("publish-route");
  assert.ok(route, "publish-route spec must exist (it owns the whole fcMode label chain)");
  assert.ok(
    (byId.get("editorgen-stable-ids")?.dependsOn ?? []).includes("publish-route"),
    "editorgen-stable-ids must depend on publish-route (the fcMode parameter source)",
  );
  const active = activeSelection(specsDir);
  assert.ok(active.present, "specs/active.json must exist");
  const { selected } = selectActive(specs, active.ids);
  const ids = selected.map((spec) => spec.id);
  assert.ok(
    ids.includes("publish-route"),
    "active selection must include publish-route so Studio Build/Publish reach the wrapper labeled publish/build and stay stock-direct",
  );
  assert.ok(
    ids.includes("editorgen-stable-ids"),
    "active selection must include editorgen-stable-ids",
  );
  const ordered = orderSpecsByDependencies(selected).map((spec) => spec.id);
  assert.ok(
    ordered.indexOf("publish-route") < ordered.indexOf("editorgen-stable-ids"),
    "publish-route must order before editorgen-stable-ids",
  );
  const routeText = JSON.stringify(route?.files ?? []);
  assert.ok(
    routeText.includes("FCC_BUILD_KIND"),
    "publish-route must forward fcMode as FCC_BUILD_KIND",
  );
  assert.ok(
    routeText.includes("GenerateEditorLib(fcMode)"),
    "publish-route must thread fcMode into GenerateEditorLib",
  );
  const stableReplacements = (byId.get("editorgen-stable-ids")?.files ?? []).flatMap((file) =>
    (file.replacements ?? []).map((replacement) => replacement.replace),
  );
  assert.ok(
    stableReplacements.some((text) => text.includes('fcMode!=="publish"')),
    "ID stabilization must be gated off for publish/build (stock-most publish behavior)",
  );
});

test("schema: description parses and retired specs must carry retiredReason/retiredDate", () => {
  const dir = tempDir();
  const base = {
    id: "old",
    title: "Old thing",
    risk: "low",
    files: [{ path: "js/a.js", replacements: [{ find: "A", replace: "B", count: 1 }] }],
  };
  writeTree(dir, { "retired/old.spec.json": JSON.stringify(base) });
  const errors = validateSpecs(dir);
  assert.ok(
    errors.some((error) => error.includes("retiredReason")),
    `retired spec without reason must fail validation, got: ${errors.join("\n")}`,
  );
  writeTree(dir, {
    "retired/old.spec.json": JSON.stringify({
      ...base,
      description: "Longer explanation of what the retired patch did.",
      retiredReason: "broke in live test (evidence: docs/example.md)",
      retiredDate: "2026-12-23",
    }),
  });
  assert.deepEqual(validateSpecs(dir), []);
  const specs = loadSpecs(dir);
  assert.equal(specs[0]?.description, "Longer explanation of what the retired patch did.");
  assert.equal(specs[0]?.retiredReason, "broke in live test (evidence: docs/example.md)");
  assert.equal(specs[0]?.retiredDate, "2026-12-23");
});

test("real catalog validates clean against the spec schema", () => {
  const specsDir = resolve(__dirname, "..", "..", "..", "specs");
  assert.deepEqual(validateSpecs(specsDir), []);
});

test("schema strictness: unknown keys, risk enum, filename must match id", () => {
  const dir = tempDir();
  const base = {
    id: "x",
    title: "X",
    risk: "low",
    files: [{ path: "js/a.js", replacements: [{ find: "A", replace: "B", count: 1 }] }],
  };
  writeTree(dir, { "x.spec.json": JSON.stringify({ ...base, dependOn: ["y"] }) });
  let errors = validateSpecs(dir);
  assert.ok(
    errors.some((error) => error.includes("unknown field 'dependOn'")),
    `unknown top-level key must be rejected, got: ${errors.join("\n")}`,
  );
  writeTree(dir, { "x.spec.json": JSON.stringify({ ...base, risk: "urgent" }) });
  errors = validateSpecs(dir);
  assert.ok(
    errors.some((error) => error.includes("'risk' must be one of low|medium|high")),
    `bad risk enum must be rejected, got: ${errors.join("\n")}`,
  );
  writeTree(dir, { "wrong-name.spec.json": JSON.stringify(base) });
  errors = validateSpecs(dir);
  assert.ok(
    errors.some((error) => error.includes("file name must be 'x.spec.json'")),
    `filename/id mismatch must be rejected, got: ${errors.join("\n")}`,
  );
});

test("active selection integrity: unknown/dup ids, dependsOn closure, publish-route", () => {
  const dir = tempDir();
  const mk = (id: string, extra: Record<string, unknown> = {}) =>
    JSON.stringify({
      id,
      title: id,
      risk: "low",
      ...extra,
      files: [{ path: "js/a.js", replacements: [{ find: "A", replace: "B", count: 1 }] }],
    });
  writeTree(dir, {
    "publish-route.spec.json": mk("publish-route"),
    "consumer.spec.json": mk("consumer", { dependsOn: ["publish-route"] }),
    "active.json": JSON.stringify({ selected: ["consumer"] }),
  });
  let errors = validateSpecs(dir);
  assert.ok(
    errors.some((error) =>
      error.includes("dependsOn 'publish-route' is not in the active selection"),
    ),
    `broken closure must be rejected, got: ${errors.join("\n")}`,
  );
  assert.ok(
    errors.some((error) => error.includes("publish-route")),
    `missing publish-route must be named, got: ${errors.join("\n")}`,
  );
  writeTree(dir, {
    "publish-route.spec.json": mk("publish-route"),
    "consumer.spec.json": mk("consumer", { dependsOn: ["publish-route"] }),
    "active.json": JSON.stringify({ selected: ["publish-route", "consumer", "ghost", "consumer"] }),
  });
  errors = validateSpecs(dir);
  assert.ok(
    errors.some((error) => error.includes("unknown spec id 'ghost'")),
    `unknown active id: ${errors.join("\n")}`,
  );
  assert.ok(
    errors.some((error) => error.includes("duplicate selected id 'consumer'")),
    `dup active id: ${errors.join("\n")}`,
  );
  writeTree(dir, {
    "publish-route.spec.json": mk("publish-route"),
    "consumer.spec.json": mk("consumer", { dependsOn: ["publish-route"] }),
    "active.json": JSON.stringify({ selected: ["publish-route", "consumer"] }),
  });
  assert.deepEqual(validateSpecs(dir), []);
});
