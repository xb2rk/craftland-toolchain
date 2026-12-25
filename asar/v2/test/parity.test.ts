import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

const repoRoot = join(__dirname, "..", "..", "..", "..");
const oldStock = join(repoRoot, "evidence", "v2", "stock", "app-50f8678c.asar");
const v1Cli = join(repoRoot, "asar", "v1", "dist", "src", "cli.js");
const v2Cli = join(repoRoot, "asar", "v2", "dist", "src", "cli.js");
const catalogDir = join(repoRoot, "asar", "v2", "catalog");
// SHA256 of the v1-equivalent candidate on frozen old stock: v1 active set
// minus ui-controls-no-expand-on-hover (retired 2026-12-25, see SPEC-AUDIT.md).
// The pre-retirement oracle was 7e5dd798b936c4e089b7fa209a68e09f0285a5ba20b2ec6f0b59e062570e22a1.
const V1_OLD_CANDIDATE_SHA256 = "853b95ab5190fac4cc56498c83b47e98e425218dedf753a994cc88ffd28072d6";

function sha256File(p: string): string {
  const { readFileSync } = require("node:fs") as typeof import("node:fs");
  return createHash("sha256").update(readFileSync(p)).digest("hex");
}

test(
  "v2 build on frozen old stock is byte-identical to v1 active candidate",
  { skip: !existsSync(oldStock) },
  () => {
    const dir = mkdtempSync(join(tmpdir(), "v2par-"));
    const v2Out = join(dir, "v2-old.asar");
    execFileSync(
      process.execPath,
      [v2Cli, "build", "--stock", oldStock, "--catalog", catalogDir, "--out", v2Out, "--strict"],
      {
        stdio: "pipe",
      },
    );
    assert.equal(sha256File(v2Out), V1_OLD_CANDIDATE_SHA256);
    if (existsSync(v1Cli)) {
      // Build the v1 oracle with the retired spec removed from its selection.
      const v1Specs = join(dir, "v1-specs");
      cpSync(join(repoRoot, "asar", "v1", "specs"), v1Specs, { recursive: true });
      const activePath = join(v1Specs, "active.json");
      const active = JSON.parse(readFileSync(activePath, "utf8")) as { selected: string[] };
      active.selected = active.selected.filter((id) => id !== "ui-controls-no-expand-on-hover");
      writeFileSync(activePath, JSON.stringify(active));
      const v1Out = join(dir, "v1-old.asar");
      execFileSync(
        process.execPath,
        [v1Cli, "build", "--stock", oldStock, "--specs", v1Specs, "--out", v1Out],
        { stdio: "pipe" },
      );
      assert.equal(sha256File(v1Out), sha256File(v2Out));
    }
  },
);
