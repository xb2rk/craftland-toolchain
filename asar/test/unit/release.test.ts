import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import {
  ReleaseManifestError,
  compilerSha,
  inventoryRuntime,
  loadManifest,
  sha256File,
  verifyArtifactPin,
  verifyCandidateArtifact,
  verifyManifestRuntimePin,
  verifyRuntimeInventory,
} from "../../src/release/manifest";
import type { Manifest, ManifestStock } from "../../src/release/manifest";
import { writeTree } from "../support/helpers";

function tempDir(t: { after: (fn: () => void) => void }): string {
  const dir = mkdtempSync(join(tmpdir(), "craftland-release-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
}

function sha256(text: string): string {
  return createHash("sha256").update(text, "utf8").digest("hex");
}

function setupRuntimeTree(t: { after: (fn: () => void) => void }): {
  dir: string;
  inventory: ReturnType<typeof inventoryRuntime>;
} {
  const dir = tempDir(t);
  // Create files in a non-sorted order to verify deterministic sorting.
  writeTree(dir, {
    "modules/sub/bar.txt": "bar-content",
    "main.js": "main-content",
    "modules/foo.js": "foo-content",
    "z-last.txt": "last",
    "a-first.txt": "first",
  });
  return { dir, inventory: inventoryRuntime(dir) };
}

test("inventoryRuntime sorts paths, hashes files and uses forward slashes", (t) => {
  const { dir, inventory } = setupRuntimeTree(t);
  const wantPaths = [
    "a-first.txt",
    "main.js",
    "modules/foo.js",
    "modules/sub/bar.txt",
    "z-last.txt",
  ];
  assert.deepEqual(
    inventory.map((file) => file.path),
    wantPaths,
  );
  const wantContent: Record<string, string> = {
    "a-first.txt": "first",
    "main.js": "main-content",
    "modules/foo.js": "foo-content",
    "modules/sub/bar.txt": "bar-content",
    "z-last.txt": "last",
  };
  for (const file of inventory) {
    assert.equal(file.path.includes("\\"), false);
    assert.equal(file.size, Buffer.byteLength(wantContent[file.path] as string));
    assert.equal(file.sha256, sha256(wantContent[file.path] as string));
    assert.equal(file.sha256, sha256File(join(dir, file.path)));
  }
  assert.doesNotThrow(() => verifyRuntimeInventory(dir, inventory));
});

test("verifyRuntimeInventory catches hash, size, missing and extra files", (t) => {
  const { dir, inventory } = setupRuntimeTree(t);

  const tampered = join(dir, "modules", "foo.js");
  writeFileSync(tampered, "foo-contenX");
  assert.throws(
    () => verifyRuntimeInventory(dir, inventory),
    (err: unknown) =>
      err instanceof ReleaseManifestError &&
      /runtime inventory mismatch/.test(err.message) &&
      /mismatch \[modules\/foo\.js\]/.test(err.message),
  );
  writeFileSync(tampered, "foo-content");

  const wrongSize = inventory.map((file) =>
    file.path === "main.js" ? { ...file, size: file.size + 1 } : file,
  );
  assert.throws(() => verifyRuntimeInventory(dir, wrongSize), /mismatch \[main\.js\]/);

  rmSync(join(dir, "main.js"));
  assert.throws(() => verifyRuntimeInventory(dir, inventory), /missing \[main\.js\]/);
  writeFileSync(join(dir, "main.js"), "main-content");

  writeTree(dir, { "modules/extra.js": "extra" });
  assert.throws(() => verifyRuntimeInventory(dir, inventory), /extra \[modules\/extra\.js\]/);
});

test("verifyRuntimeInventory summarizes multiple offending paths deterministically", (t) => {
  const dir = tempDir(t);
  writeTree(dir, {
    "a.txt": "a",
    "b.txt": "b",
    "c.txt": "c",
    "d.txt": "d",
    "e.txt": "e",
  });
  const inventory = inventoryRuntime(dir);
  for (const name of ["a.txt", "b.txt", "c.txt", "d.txt", "e.txt"]) {
    rmSync(join(dir, name));
  }
  assert.throws(
    () => verifyRuntimeInventory(dir, inventory),
    /missing \[a\.txt, b\.txt, c\.txt, \+2 more\]/,
  );
});

test("root DISABLE is user data; nested DISABLE is managed payload", (t) => {
  const { dir, inventory } = setupRuntimeTree(t);
  writeFileSync(join(dir, "DISABLE"), "user-data");
  assert.doesNotThrow(() => verifyRuntimeInventory(dir, inventory));
  const afterRootDisable = inventoryRuntime(dir);
  assert.equal(
    afterRootDisable.some((file) => file.path === "DISABLE"),
    false,
  );
  assert.deepEqual(afterRootDisable, inventory);

  writeTree(dir, { "modules/DISABLE": "not-user-data" });
  const nested = inventoryRuntime(dir);
  assert.equal(
    nested.some((file) => file.path === "modules/DISABLE"),
    true,
  );
  assert.throws(() => verifyRuntimeInventory(dir, inventory), /extra \[modules\/DISABLE\]/);
});

test("loadManifest preserves legacy manifests and runtime pins", (t) => {
  const dir = tempDir(t);
  const legacyPath = join(dir, "v1.0.0.json");
  writeFileSync(
    legacyPath,
    JSON.stringify({
      features: ["x"],
      version: "1.0.0",
      artifacts: {},
      stock: {
        app_asar: { file: "app.asar", sha256: "abc", size: 3 },
        fccompile_real: { file: "fccompile", sha256: "def", size: 4 },
      },
      built_at: "2026-12-18T00:00:00Z",
    }),
  );
  const legacy = loadManifest(legacyPath);
  assert.equal(legacy.version, "1.0.0");
  assert.deepEqual(legacy.features, ["x"]);
  assert.equal(legacy.runtime, undefined);
  assert.equal(legacy.stock.app_asar?.sha256, "abc");
  assert.equal(legacy.raw.built_at, "2026-12-18T00:00:00Z");

  const pinnedPath = join(dir, "v2.0.0.json");
  writeFileSync(
    pinnedPath,
    JSON.stringify({
      features: [],
      version: "2.0.0",
      artifacts: {},
      stock: {
        app_asar: { file: "app.asar", sha256: "abc" },
        fccompile_real: { file: "fccompile", sha256: "def" },
      },
      runtime: [{ path: "main.js", sha256: "deadbeef", size: 42 }],
    }),
  );
  const pinned = loadManifest(pinnedPath);
  assert.deepEqual(pinned.runtime, [{ path: "main.js", sha256: "deadbeef", size: 42 }]);
});

test("loadManifest rejects invalid JSON and malformed shapes", (t) => {
  const dir = tempDir(t);
  const badJson = join(dir, "bad.json");
  writeFileSync(badJson, "{not json");
  assert.throws(() => loadManifest(badJson), ReleaseManifestError);

  const base = {
    features: [],
    version: "1.0.0",
    artifacts: {},
    stock: {},
  };
  const cases: Array<[string, unknown]> = [
    ["top-level array", []],
    ["missing version", { ...base, version: undefined }],
    ["numeric version", { ...base, version: 1 }],
    ["missing artifacts", { ...base, artifacts: undefined }],
    ["artifact without sha256", { ...base, artifacts: { x: { file: "a" } } }],
    ["missing stock", { ...base, stock: undefined }],
    ["stock missing file", { ...base, stock: { app_asar: { sha256: "abc" } } }],
    ["features not strings", { ...base, features: ["ok", 1] }],
    ["runtime not array", { ...base, runtime: {} }],
    ["runtime bad entry", { ...base, runtime: [{ path: "a.js", sha256: "abc", size: -1 }] }],
  ];
  for (const [label, payload] of cases) {
    const path = join(dir, `${label.replace(/[^a-z0-9]+/gi, "-")}.json`);
    writeFileSync(path, JSON.stringify(payload));
    assert.throws(() => loadManifest(path), ReleaseManifestError, label);
  }
});

test("compilerSha matches parked/live pins and rejects conflicts", () => {
  const digest = "aabbcc";
  const cases: Array<{ real: string; live: string; want: string; conflict: boolean }> = [
    { real: "", live: "", want: "", conflict: false },
    { real: digest, live: "", want: digest, conflict: false },
    { real: "", live: digest, want: digest, conflict: false },
    { real: digest, live: "AABBCC", want: digest, conflict: false },
    { real: digest, live: "ddeeff", want: "", conflict: true },
  ];
  for (const item of cases) {
    const stock: ManifestStock = {
      fccompile_real: { file: "parked", sha256: item.real },
      fccompile_real_live: { file: "live", sha256: item.live },
    };
    if (item.conflict) {
      assert.throws(() => compilerSha(stock), /conflicting genuine compiler pins/);
    } else {
      assert.equal(compilerSha(stock), item.want);
    }
  }
});

test("verifyArtifactPin checks sha256 and recorded size", (t) => {
  const dir = tempDir(t);
  const candidate = join(dir, "candidate.asar");
  const content = Buffer.from("candidate-content");
  writeFileSync(candidate, content);
  const good = { file: "candidate.asar", sha256: sha256File(candidate), size: content.length };
  const digest = verifyArtifactPin(candidate, good, "app_asar_candidate");
  assert.equal(digest.sha256, good.sha256);
  assert.equal(digest.size, content.length);

  assert.throws(
    () => verifyArtifactPin(candidate, { ...good, sha256: "0".repeat(64) }, "candidate"),
    /artifact pin mismatch for candidate.*sha256 expected/,
  );
  assert.throws(
    () => verifyArtifactPin(candidate, { ...good, size: content.length + 1 }, "candidate"),
    /artifact pin mismatch for candidate.*size expected/,
  );
  assert.throws(
    () => verifyArtifactPin(candidate, { ...good, sha256: "" }, "candidate"),
    /missing sha256 pin for candidate/,
  );
});

test("verifyCandidateArtifact enforces manifest version and candidate pin", (t) => {
  const dir = tempDir(t);
  const candidate = join(dir, "candidate.asar");
  writeFileSync(candidate, "candidate");
  const manifest: Manifest = {
    features: [],
    version: "1.0.0",
    artifacts: {
      app_asar_candidate: {
        file: "out/app.asar",
        sha256: sha256File(candidate),
        size: Buffer.byteLength("candidate"),
      },
    },
    stock: {},
    raw: {},
  };
  assert.equal(
    verifyCandidateArtifact(manifest, candidate, { expectedVersion: "1.0.0" }).sha256,
    sha256File(candidate),
  );
  assert.throws(
    () => verifyCandidateArtifact(manifest, candidate, { expectedVersion: "2.0.0" }),
    /does not match expected 2\.0\.0/,
  );
  assert.throws(
    () =>
      verifyCandidateArtifact({ ...manifest, artifacts: {} }, candidate, {
        expectedVersion: "1.0.0",
      }),
    /missing release artifact pin "app_asar_candidate"/,
  );
});

test("verifyManifestRuntimePin verifies pins and treats legacy manifests as unpinned", (t) => {
  const { dir, inventory } = setupRuntimeTree(t);
  const pinned: Manifest = {
    features: [],
    version: "1.0.0",
    artifacts: {},
    stock: {},
    runtime: inventory,
    raw: {},
  };
  const clean = verifyManifestRuntimePin(dir, pinned);
  assert.equal(clean.pinned, true);
  assert.deepEqual(clean.inventory, inventory);

  writeFileSync(join(dir, "main.js"), "main-contenX");
  assert.throws(() => verifyManifestRuntimePin(dir, pinned), /mismatch \[main\.js\]/);
  writeFileSync(join(dir, "main.js"), "main-content");

  const legacy: Manifest = {
    features: [],
    version: "1.0.0",
    artifacts: {},
    stock: {},
    raw: {},
  };
  writeTree(dir, { "legacy-extra.txt": "extra" });
  const legacyCheck = verifyManifestRuntimePin(dir, legacy);
  assert.equal(legacyCheck.pinned, false);
  assert.ok(legacyCheck.inventory.some((file) => file.path === "legacy-extra.txt"));

  const emptyPin = verifyManifestRuntimePin(dir, { ...legacy, runtime: [] });
  assert.equal(emptyPin.pinned, false);
});

test("release helper does not mutate manifest source files", (t) => {
  const dir = tempDir(t);
  const path = join(dir, "manifest.json");
  const content = JSON.stringify({
    version: "1.0.0",
    features: [],
    artifacts: {},
    stock: {},
  });
  writeFileSync(path, content);
  loadManifest(path);
  assert.equal(readFileSync(path, "utf8"), content);
});
