import assert from "node:assert/strict";
import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

import { run } from "../../src/cli";
import { auditModules } from "../../src/loader/audit";
import { makeArchive } from "../support/helpers";

const DIST_ROOT = resolve(__dirname, "..", "..");
const RUNTIME_ROOT = join(DIST_ROOT, "runtime");

function stockPath(): string | null {
  const candidate =
    process.env.FC_TRACK_B_STOCK ??
    join(process.cwd(), "..", "evidence", "track-b", "stock", "app-50f8678c.asar");
  return existsSync(candidate) ? candidate : null;
}

function specsDir(): string | null {
  const candidate =
    process.env.FC_TRACK_B_STAGED_SPECS ??
    join(process.cwd(), "..", "evidence", "track-b", "work", "_specs");
  return existsSync(candidate) ? candidate : null;
}

function collect() {
  const out: string[] = [];
  const err: string[] = [];
  return {
    io: { stdout: (line: string) => out.push(line), stderr: (line: string) => err.push(line) },
    out,
    err,
  };
}

test("auditModules passes against the real stock archive", (t) => {
  const stock = stockPath();
  if (!stock) {
    t.skip("stock archive not available; set FC_TRACK_B_STOCK");
    return;
  }
  const staged = specsDir();
  const lines: string[] = [];
  const result = auditModules({
    stockPath: stock,
    runtimeDir: RUNTIME_ROOT,
    specsDir: staged ?? undefined,
    out: (line) => lines.push(line),
  });
  assert.deepEqual(result.failures, []);
  assert.equal(result.ok, true);
  assert.ok(result.checks.length >= 15);
  assert.ok(result.checks.every((check) => check.ok));
  assert.ok(result.checks.some((check) => check.name === "compile-dedupe DI container"));
  assert.ok(result.checks.some((check) => check.name === "moduleId hint log-method-filters=93161"));
  assert.ok(lines.some((line) => line.startsWith("module audit:")));
});

test("auditModules reports missing module files and unavailable bindings", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-audit-"));
  try {
    const stockFile = join(dir, "stock.asar");
    writeFileSync(stockFile, makeArchive({ "js/main.js": "console.log('ok');" }).data);
    const runtime = join(dir, "runtime");
    const { mkdirSync } = require("node:fs") as typeof import("node:fs");
    mkdirSync(join(runtime, "modules"), { recursive: true });
    writeFileSync(
      join(runtime, "manifest.json"),
      JSON.stringify({
        version: 1,
        modules: [
          {
            id: "cache-uptodate",
            file: "modules/cache-uptodate.js",
            contexts: ["renderer"],
            options: { moduleId: 80115 },
          },
          {
            id: "compile-dedupe",
            file: "modules/compile-dedupe.js",
            contexts: ["renderer"],
            options: { hostModuleId: 87188 },
          },
        ],
      }),
    );
    const lines: string[] = [];
    const result = auditModules({
      stockPath: stockFile,
      runtimeDir: runtime,
      out: (line) => lines.push(line),
    });
    assert.equal(result.ok, false);
    assert.ok(result.failures.some((f) => f.includes("module file cache-uptodate")));
    assert.ok(result.failures.some((f) => f.includes("moduleId hint cache-uptodate=80115")));
    assert.ok(result.failures.some((f) => f.includes("helper _proto-scan for cache-uptodate")));
    assert.ok(result.failures.some((f) => f.includes("compile-dedupe DI container")));
    assert.ok(result.failures.some((f) => f.includes("compile-dedupe token/factory")));
    assert.ok(result.failures.some((f) => f.includes("compile-dedupe token name")));
    assert.ok(lines.some((line) => line.startsWith("FAIL module file cache-uptodate")));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("loader audit CLI validates flags and maps failures to exit 1", () => {
  let res = collect();
  assert.equal(run(["loader", "audit"], res.io), 1);
  assert.match(res.err.join("\n"), /loader audit requires --stock and --runtime/);

  const dir = mkdtempSync(join(tmpdir(), "craftland-audit-cli-"));
  try {
    const stockFile = join(dir, "stock.asar");
    writeFileSync(stockFile, makeArchive({ "js/main.js": "console.log('ok');" }).data);
    const runtime = join(dir, "runtime");
    const { mkdirSync } = require("node:fs") as typeof import("node:fs");
    mkdirSync(join(runtime, "modules"), { recursive: true });
    writeFileSync(
      join(runtime, "manifest.json"),
      JSON.stringify({
        version: 1,
        modules: [{ id: "missing", file: "modules/missing.js", contexts: ["renderer"] }],
      }),
    );
    res = collect();
    assert.equal(
      run(["loader", "audit", "--stock", stockFile, "--runtime", runtime], res.io),
      1,
      res.err.join("\n"),
    );
    assert.ok(res.out.some((line) => line.includes("FAIL module file missing")));
    assert.ok(res.out.some((line) => line.startsWith("module audit: 0/1 checks pass, 1 failure")));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
