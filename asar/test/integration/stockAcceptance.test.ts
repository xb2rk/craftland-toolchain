import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdtempSync, readdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

import { generateCowTest } from "../../src/accept/cow";
import { run } from "../../src/cli";
import { stageCombined, stageTrial } from "../../src/specs/stage";

const DIST_ROOT = resolve(__dirname, "../..");
const RUNTIME_ROOT = join(DIST_ROOT, "runtime");
const SPECS_DIR = join(DIST_ROOT, "..", "specs");

function resolveUniqueChunk(jsDir: string, prefix: string): string {
  const names = readdirSync(jsDir)
    .filter((name) => {
      if (!name.startsWith(`${prefix}.`) || !name.endsWith(".js")) {
        return false;
      }
      const rest = name.slice(prefix.length + 1, -".js".length);
      return rest !== "" && !rest.includes(".");
    })
    .sort();
  assert.equal(names.length, 1, `expected unique ${prefix}.*.js in ${jsDir}`);
  return join(jsDir, names[0] as string);
}

function oracleHarnessesDir(): string | null {
  if (process.env.FC_PATCHER_ORACLE_HARNESSES) {
    return existsSync(process.env.FC_PATCHER_ORACLE_HARNESSES)
      ? process.env.FC_PATCHER_ORACLE_HARNESSES
      : null;
  }
  const modules =
    process.env.FC_PATCHER_ORACLE_MODULES ??
    "C:\\Users\\N0BODY\\Documents\\Git\\craftland-patcher\\asar\\runtime\\modules";
  const candidate = resolve(modules, "..", "..", "tests", "harnesses");
  return existsSync(candidate) ? candidate : null;
}

test("stock acceptance: trial candidate COW equivalence and old feature harnesses", (t) => {
  const stock =
    process.env.FC_TRACK_B_STOCK ??
    join(process.cwd(), "..", "evidence", "track-b", "stock", "app-50f8678c.asar");
  if (!existsSync(stock)) {
    t.skip("stock archive not available; set FC_TRACK_B_STOCK");
    return;
  }
  const tmp = mkdtempSync(join(tmpdir(), "craftland-accept-"));
  const prodStaging = join(tmp, "_staging");
  const trialStaging = join(tmp, "_trial-specs");
  stageCombined(SPECS_DIR, prodStaging);
  stageTrial(SPECS_DIR, prodStaging, trialStaging);
  const candidate = join(tmp, "app.trial.asar");
  const extracted = join(tmp, "extracted");
  const stdout: string[] = [];
  const stderr: string[] = [];
  const code = run(
    [
      "build",
      "--stock",
      stock,
      "--specs",
      trialStaging,
      "--out",
      candidate,
      "--extracted-dir",
      extracted,
      "--studio-dir",
      join(tmp, "fake-studio"),
    ],
    { stdout: (line) => stdout.push(line), stderr: (line) => stderr.push(line) },
  );
  assert.equal(code, 0, `trial candidate build failed:\n${stderr.join("\n")}`);

  const common = resolveUniqueChunk(join(extracted, "js"), "common~");
  const cowOut = join(tmp, "cow-test.mjs");
  generateCowTest(common, cowOut);
  const cow = spawnSync(process.execPath, [cowOut], { cwd: tmp, encoding: "utf8" });
  assert.equal(cow.status, 0, `cow test failed:\n${cow.stdout}${cow.stderr}`);
  assert.match(cow.stdout, /COW TEST PASS/);

  const harnesses = oracleHarnessesDir();
  if (!harnesses) {
    t.diagnostic("old feature harnesses not available; COW-only stock acceptance ran");
    return;
  }
  const oracleAsarRoot = resolve(harnesses, "..", "..");
  const oracleSpecs = join(oracleAsarRoot, "specs");
  if (!existsSync(oracleSpecs)) {
    t.diagnostic("old oracle specs missing; feature harnesses skipped");
    return;
  }
  const layout = join(tmp, "oracle");
  cpSync(harnesses, join(layout, "asar", "tests", "harnesses"), { recursive: true });
  cpSync(RUNTIME_ROOT, join(layout, "asar", "runtime"), { recursive: true });
  cpSync(oracleSpecs, join(layout, "asar", "specs"), { recursive: true });
  const oracleTools = join(oracleAsarRoot, "tools");
  if (existsSync(oracleTools)) {
    cpSync(oracleTools, join(layout, "asar", "tools"), { recursive: true });
  }
  cpSync(extracted, join(layout, "extracted"), { recursive: true });
  const harnessDir = join(layout, "asar", "tests", "harnesses");
  const files = readdirSync(harnessDir)
    .filter((name) => /^harness_.*\.js$/.test(name))
    .sort();
  assert.ok(files.length > 0, "no harness_*.js found in oracle harnesses dir");
  const failures: string[] = [];
  for (const file of files) {
    const result = spawnSync(process.execPath, [join(harnessDir, file)], {
      cwd: layout,
      encoding: "utf8",
      env: { ...process.env, CRAFT_VERIFY_DIR: layout },
    });
    if (result.status !== 0) {
      const detail = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim().slice(0, 800);
      failures.push(`${file} (exit ${result.status}):\n${detail}`);
    }
  }
  assert.equal(failures.length, 0, `feature harness failures:\n${failures.join("\n\n")}`);
});
