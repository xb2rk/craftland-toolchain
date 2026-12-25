import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { run } from "../src/cli";
import type { CliIO } from "../src/cli";
import { buildSyntheticAsar, syntheticFiles } from "./support/synthetic";

function captureIo(): CliIO & { out: string[]; err: string[] } {
  const out: string[] = [];
  const err: string[] = [];
  return { out, err, stdout: (l) => out.push(l), stderr: (l) => err.push(l) };
}

function setup() {
  const dir = mkdtempSync(join(tmpdir(), "v2cli-"));
  const stock = join(dir, "stock.asar");
  writeFileSync(
    stock,
    buildSyntheticAsar(syntheticFiles({ "js/editorview.abcd1234.js": "hello();" })),
  );
  const catDir = join(dir, "catalog");
  const { mkdirSync } = require("node:fs") as typeof import("node:fs");
  mkdirSync(catDir, { recursive: true });
  const catalog = {
    schemaVersion: 2,
    baselineId: "x",
    selection: ["publish-route"],
    denyList: [],
    specs: [
      {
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
      },
    ],
    dispositions: [],
  };
  writeFileSync(join(catDir, "catalog.json"), JSON.stringify(catalog));
  return { dir, stock, catDir };
}

test("cli build --dry-run --strict writes report and no asar", () => {
  const { dir, stock, catDir } = setup();
  const out = join(dir, "cand.asar");
  const report = join(dir, "report.json");
  const io = captureIo();
  const code = run(
    [
      "build",
      "--stock",
      stock,
      "--catalog",
      catDir,
      "--out",
      out,
      "--dry-run",
      "--strict",
      "--report",
      report,
    ],
    io,
  );
  assert.equal(code, 0, io.err.join("\n"));
  assert.equal(existsSync(out), false);
  const rep = JSON.parse(readFileSync(report, "utf8")) as {
    baselineId: string;
    problems: unknown[];
  };
  assert.match(rep.baselineId, /^[0-9a-f]{16}$/);
  assert.deepEqual(rep.problems, []);
});

test("cli build without dry-run writes candidate", () => {
  const { dir, stock, catDir } = setup();
  const out = join(dir, "cand.asar");
  const io = captureIo();
  const code = run(["build", "--stock", stock, "--catalog", catDir, "--out", out, "--strict"], io);
  assert.equal(code, 0, io.err.join("\n"));
  assert.ok(existsSync(out));
});

test("cli snapshot writes baseline json", () => {
  const { dir, stock } = setup();
  const out = join(dir, "baseline.json");
  const io = captureIo();
  assert.equal(run(["snapshot", "--stock", stock, "--out", out], io), 0);
  const snap = JSON.parse(readFileSync(out, "utf8")) as { version: string; leaves: number };
  assert.equal(snap.version, "1.20.4825069");
  assert.equal(snap.leaves, 11);
});

test("cli validate accepts catalog dir", () => {
  const { catDir } = setup();
  const io = captureIo();
  assert.equal(run(["validate", "--catalog", catDir], io), 0, io.err.join("\n"));
  assert.equal(run(["catalog", "validate", catDir], io), 0, io.err.join("\n"));
});
