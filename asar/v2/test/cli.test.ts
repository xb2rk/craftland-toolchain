import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { run } from "../src/cli";
import type { CliIO } from "../src/cli";
import type { CatalogV2 } from "../src/types";
import { writeSplitCatalog } from "./support/catalog";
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
  writeSplitCatalog(catDir, catalog as unknown as CatalogV2);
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

test("cli catalog list and show work on the split layout", () => {
  const { catDir } = setup();
  const io = captureIo();
  assert.equal(run(["catalog", "list", "--catalog", catDir], io), 0, io.err.join("\n"));
  assert.ok(io.out.some((l) => l.startsWith("publish-route\tproduction\tactive")));
  assert.ok(io.out.some((l) => l.startsWith("total=1")));

  const io2 = captureIo();
  assert.equal(
    run(["catalog", "list", "--catalog", catDir, "--status", "trial"], io2),
    0,
    io2.err.join("\n"),
  );
  assert.ok(io2.out.some((l) => l.startsWith("total=0")));

  const io3 = captureIo();
  assert.equal(
    run(["catalog", "show", "publish-route", "--catalog", catDir], io3),
    0,
    io3.err.join("\n"),
  );
  assert.ok(io3.out.join("\n").includes('"id": "publish-route"'));

  const io4 = captureIo();
  assert.equal(run(["catalog", "show", "no-such-spec", "--catalog", catDir], io4), 1);
});
