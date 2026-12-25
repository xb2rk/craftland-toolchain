import assert from "node:assert/strict";
import { test } from "node:test";

import { loadCatalog, selectActive, validateCatalog } from "../src/catalog";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

function minimalCatalog(): Record<string, unknown> {
  return {
    schemaVersion: 2,
    baselineId: "32d0f0d4fbab3467",
    selection: ["loader", "publish-route"],
    denyList: ["cache-server"],
    specs: [
      {
        id: "loader",
        title: "Loader",
        risk: "medium",
        status: "production",
        targets: [
          {
            selector: { kind: "entry", value: "editorview" },
            patches: [{ id: "head", prependSnippet: "snippets/renderer-loader.js" }],
          },
        ],
      },
      {
        id: "publish-route",
        title: "Publish route",
        risk: "medium",
        status: "production",
        dependsOn: ["loader"],
        targets: [
          {
            selector: { kind: "chunk", value: "2650" },
            patches: [{ id: "p1", find: "a", replace: "b" }],
          },
        ],
        invariants: ["publishLabelChain"],
      },
    ],
    dispositions: [],
  };
}

test("validateCatalog accepts a minimal valid catalog", () => {
  assert.deepEqual(validateCatalog(minimalCatalog()), []);
});

test("validateCatalog rejects unknown top-level keys", () => {
  const c = minimalCatalog();
  c["bogus"] = 1;
  assert.ok(validateCatalog(c).some((e) => e.includes("bogus") || e.includes("unrecognized")));
});

test("validateCatalog rejects an invalid risk value", () => {
  const c = minimalCatalog();
  (c["specs"] as Array<Record<string, unknown>>)[0]!["risk"] = "published";
  assert.ok(validateCatalog(c).length > 0);
});

test("validateCatalog rejects retired spec without reason/date", () => {
  const c = minimalCatalog();
  (c["specs"] as Array<Record<string, unknown>>)[0]!["status"] = "retired";
  const errs = validateCatalog(c);
  assert.ok(errs.some((e) => e.includes("retiredReason")));
});

test("validateCatalog rejects selection missing dependsOn dependency", () => {
  const c = minimalCatalog();
  c["selection"] = ["publish-route"];
  assert.ok(validateCatalog(c).some((e) => e.includes("dependsOn")));
});

test("validateCatalog rejects catalog without publish-route in selection", () => {
  const c = minimalCatalog();
  c["selection"] = ["loader"];
  assert.ok(validateCatalog(c).some((e) => e.includes("publish-route")));
});

test("loadCatalog and selectActive work from disk", () => {
  const dir = mkdtempSync(join(tmpdir(), "v2cat-"));
  writeFileSync(join(dir, "catalog.json"), JSON.stringify(minimalCatalog()));
  const catalog = loadCatalog(dir);
  const { selected } = selectActive(catalog);
  assert.deepEqual(
    selected.map((s) => s.id),
    ["loader", "publish-route"],
  );
});

test("selectActive rejects deny-listed spec", () => {
  const catalog = loadCatalogFrom(minimalCatalog());
  assert.throws(() => selectActive(catalog, ["cache-server"]), /deny/);
});

function loadCatalogFrom(raw: unknown) {
  const dir = mkdtempSync(join(tmpdir(), "v2cat-"));
  writeFileSync(join(dir, "catalog.json"), JSON.stringify(raw));
  return loadCatalog(dir);
}
