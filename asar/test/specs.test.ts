import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { applySpecs } from "../src/specs/apply";
import { chunkMap, resolveSpecPath } from "../src/specs/chunk";
import { loadAnchorAllowlist, lintAnchors } from "../src/specs/anchor";
import {
  activeSelection,
  loadSpecs,
  selectActive,
  selectSpecs,
  validateSpecs,
} from "../src/specs/load";
import { writeTree } from "./helpers";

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
