import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

const repoRoot = join(__dirname, "..", "..", "..", "..");
const oldStock = join(repoRoot, "evidence", "v2", "stock", "app-50f8678c.asar");
const v1Cli = join(repoRoot, "asar", "v1", "dist", "src", "cli.js");
const v2Cli = join(repoRoot, "asar", "v2", "dist", "src", "cli.js");
const catalogDir = join(repoRoot, "asar", "v2", "catalog");
// SHA256 of the v1 active candidate built on frozen old stock (oracle).
const V1_OLD_CANDIDATE_SHA256 = "7e5dd798b936c4e089b7fa209a68e09f0285a5ba20b2ec6f0b59e062570e22a1";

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
      const v1Out = join(dir, "v1-old.asar");
      execFileSync(
        process.execPath,
        [
          v1Cli,
          "build",
          "--stock",
          oldStock,
          "--specs",
          join(repoRoot, "asar", "v1", "specs"),
          "--out",
          v1Out,
        ],
        { stdio: "pipe" },
      );
      assert.equal(sha256File(v1Out), sha256File(v2Out));
    }
  },
);
