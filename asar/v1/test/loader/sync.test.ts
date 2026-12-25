import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { syncPatchmods, SyncError } from "../../src/loader/sync";

function makeSource(extraFiles: Record<string, string> = {}): string {
  const root = mkdtempSync(join(tmpdir(), "craftland-sync-src-"));
  writeFileSync(
    join(root, "manifest.json"),
    JSON.stringify({
      version: 1,
      stockPackage: "1.20.4813431",
      modules: [{ id: "warn-off", file: "modules/warn-off.js", contexts: ["renderer"] }],
    }),
  );
  mkdirSync(join(root, "modules"), { recursive: true });
  writeFileSync(join(root, "modules", "warn-off.js"), "module.exports = function () {};\n");
  for (const [rel, content] of Object.entries(extraFiles)) {
    const dest = join(root, ...rel.split("/"));
    mkdirSync(join(dest, ".."), { recursive: true });
    writeFileSync(dest, content);
  }
  return root;
}

test("sync dry-run writes nothing and plans create actions", () => {
  const source = makeSource();
  const dest = join(source, "..", `${Date.now()}-dry-dest`);
  const lines: string[] = [];
  const result = syncPatchmods({
    sourceRoot: source,
    destRoot: dest,
    liveInstall: join(source, "live"),
    out: (line) => lines.push(line),
  });
  assert.equal(result.wrote, false);
  assert.equal(existsSync(dest), false);
  assert.deepEqual(
    result.plan.map((entry) => [entry.rel, entry.action]),
    [
      ["manifest.json", "create"],
      ["modules/warn-off.js", "create"],
    ],
  );
  assert.ok(lines.includes("sync_patchmods plan"));
  assert.ok(lines.some((line) => line.includes("DRY-RUN")));
  assert.ok(lines.some((line) => line.includes("DRY-RUN: no files written")));
});

test("sync --apply copies, verifies hashes, preserves unknown files and reports orphans", () => {
  const source = makeSource({ "modules/orphan.js": "module.exports = 1;\n" });
  const dest = mkdtempSync(join(tmpdir(), "craftland-sync-dest-"));
  mkdirSync(join(dest, "modules"), { recursive: true });
  writeFileSync(join(dest, "KEEP.txt"), "mine");
  writeFileSync(join(dest, "modules", "stale.js"), "old");
  writeFileSync(join(dest, "modules", "warn-off.js"), "old module");

  const lines: string[] = [];
  const result = syncPatchmods({
    sourceRoot: source,
    destRoot: dest,
    liveInstall: join(source, "live"),
    apply: true,
    out: (line) => lines.push(line),
  });
  assert.equal(result.wrote, true);
  assert.deepEqual(result.orphans, ["orphan.js"]);
  assert.deepEqual(result.preserved, ["KEEP.txt"]);
  assert.deepEqual(result.staleManaged, ["modules/stale.js"]);
  assert.match(readFileSync(join(dest, "modules", "orphan.js"), "utf8"), /module\.exports = 1/);
  assert.equal(
    readFileSync(join(dest, "modules", "warn-off.js"), "utf8"),
    "module.exports = function () {};\n",
  );
  assert.ok(lines.some((line) => line.includes("NOTE: modules/*.js not listed in manifest")));
  assert.ok(lines.some((line) => line.includes("PRESERVE (unknown file, untouched): KEEP.txt")));
  assert.ok(
    lines.some((line) =>
      line.includes("PRESERVE (modules/*.js not in source/manifest, untouched): modules/stale.js"),
    ),
  );
  assert.ok(lines.some((line) => line.startsWith("  VERIFY OK   manifest.json")));
  assert.ok(lines.some((line) => line.includes("SYNC OK: 3 file(s)")));

  // Second apply sees everything unchanged and still verifies.
  const second: string[] = [];
  const again = syncPatchmods({
    sourceRoot: source,
    destRoot: dest,
    liveInstall: join(source, "live"),
    apply: true,
    out: (line) => second.push(line),
  });
  assert.deepEqual(
    again.plan.map((entry) => entry.action),
    ["unchanged", "unchanged", "unchanged"],
  );
  assert.ok(second.some((line) => line.includes("SYNC OK: 3 file(s)")));

  rmSync(dest, { recursive: true, force: true });
  rmSync(source, { recursive: true, force: true });
});

test("sync guards: live install, missing args, dest==source, missing module", () => {
  const source = makeSource();
  const live = join(source, "live", "Craftland Studio");
  mkdirSync(live, { recursive: true });
  const usage = (fn: () => void, pattern: RegExp) => {
    assert.throws(
      fn,
      (err: unknown) =>
        err instanceof SyncError && err.kind === "usage" && pattern.test(err.message),
    );
  };
  usage(
    () =>
      syncPatchmods({
        sourceRoot: source,
        destRoot: live,
        liveInstall: live,
      }),
    /refusing destination inside the live/,
  );
  usage(
    () => syncPatchmods({ sourceRoot: source, destRoot: "", liveInstall: live }),
    /--dest is required/,
  );
  usage(
    () => syncPatchmods({ sourceRoot: source, destRoot: source, liveInstall: live }),
    /equal to the source layout root/,
  );

  const bad = mkdtempSync(join(tmpdir(), "craftland-sync-bad-"));
  writeFileSync(
    join(bad, "manifest.json"),
    JSON.stringify({
      version: 1,
      modules: [{ file: "modules/missing.js", contexts: ["main"] }],
    }),
  );
  mkdirSync(join(bad, "modules"));
  const lines: string[] = [];
  usage(
    () =>
      syncPatchmods({
        sourceRoot: bad,
        destRoot: join(bad, "out"),
        liveInstall: live,
        out: (line) => lines.push(line),
      }),
    /has no matching modules\/missing\.js/,
  );

  rmSync(bad, { recursive: true, force: true });
  rmSync(source, { recursive: true, force: true });
});
