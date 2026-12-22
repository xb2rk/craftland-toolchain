import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { extractBlobs, parseAsar } from "../../src/asar/archive";
import { run } from "../../src/cli";
import { makeArchive, writeTree } from "../support/helpers";

function collect() {
  const out: string[] = [];
  const err: string[] = [];
  return {
    io: { stdout: (line: string) => out.push(line), stderr: (line: string) => err.push(line) },
    out,
    err,
  };
}

test("CLI build applies a spec and writes an atomic candidate", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-asar-cli-"));
  const stockPath = join(dir, "stock.asar");
  const specsDir = join(dir, "specs");
  const outPath = join(dir, "out", "app.candidate.asar");
  const { data } = makeArchive({
    "js/a.js": "const marker = 'alphaMarkerOne';\n",
    "js/b.js": "const marker = 'betaMarkerTwo';\n",
  });
  writeTree(specsDir, {
    "demo.spec.json": JSON.stringify({
      id: "demo",
      title: "Demo",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replacements: [{ find: "alphaMarkerOne", replace: "ALPHA", count: 1 }],
        },
      ],
    }),
  });
  const fs = require("node:fs") as typeof import("node:fs");
  fs.writeFileSync(stockPath, data);

  const { io, out, err } = collect();
  const code = run(
    ["build", "--stock", stockPath, "--specs", specsDir, "--out", outPath, "--no-syntax-check"],
    io,
  );
  assert.equal(code, 0, err.join("\n"));
  assert.ok(out.some((line) => line.includes("out sha256:")));
  const candidate = readFileSync(outPath);
  const parsed = parseAsar(candidate);
  const blobs = extractBlobs(parsed, candidate);
  assert.match(blobs.get("js/a.js")?.toString("utf8") ?? "", /ALPHA/);
  assert.match(blobs.get("js/b.js")?.toString("utf8") ?? "", /betaMarkerTwo/);
  assert.ok(existsSync(join(dir, "out", "extracted", "js", "a.js")));
});

test("CLI build supports legacy aliases, dry-run and scan threshold flags", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-asar-cli-flags-"));
  const stockPath = join(dir, "stock.asar");
  const specsDir = join(dir, "specs");
  const outPath = join(dir, "out", "app.candidate.asar");
  const { data } = makeArchive({
    "js/a.js": "const marker = 'alphaMarkerOne';\n",
  });
  writeTree(specsDir, {
    "demo.spec.json": JSON.stringify({
      id: "demo",
      title: "Demo",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replacements: [{ find: "alphaMarkerOne", replace: "ALPHA", count: 1 }],
        },
      ],
    }),
  });
  writeFileSync(stockPath, data);

  // dry-run leaves an existing output file untouched and extracts nothing.
  const fs = require("node:fs") as typeof import("node:fs");
  fs.mkdirSync(join(dir, "out"), { recursive: true });
  writeFileSync(outPath, "sentinel");
  let res = collect();
  assert.equal(
    run(
      [
        "build",
        "--base",
        stockPath,
        "--specs-dir",
        specsDir,
        "--out",
        outPath,
        "--dry-run",
        "--min-lit-len",
        "30",
        "--dup-max-chunks",
        "4",
        "--no-syntax-check",
      ],
      res.io,
    ),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.includes("DRY-RUN OK: no output written")));
  assert.ok(res.out.some((line) => line.includes("min-lit-len=30")));
  assert.ok(res.out.some((line) => line.includes("<=4 chunks")));
  assert.equal(readFileSync(outPath, "utf8"), "sentinel");
  assert.equal(existsSync(join(dir, "out", "extracted")), false);

  // Same aliases without --dry-run write the candidate.
  res = collect();
  assert.equal(
    run(
      [
        "build",
        "--base",
        stockPath,
        "--specs-dir",
        specsDir,
        "--out",
        outPath,
        "--min-lit-len",
        "30",
        "--dup-max-chunks",
        "4",
        "--no-syntax-check",
      ],
      res.io,
    ),
    0,
    res.err.join("\n"),
  );
  assert.ok(existsSync(outPath));
  assert.notEqual(readFileSync(outPath, "utf8"), "sentinel");

  // Invalid thresholds are rejected.
  res = collect();
  assert.equal(
    run(
      [
        "build",
        "--stock",
        stockPath,
        "--specs",
        specsDir,
        "--out",
        outPath,
        "--min-lit-len",
        "0",
        "--no-syntax-check",
      ],
      res.io,
    ),
    1,
  );
  assert.match(res.err.join("\n"), /--min-lit-len must be >= 1/);
});

test("CLI build discovers stock from env and refuses live/stock destinations", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-asar-cli-default-"));
  const stockPath = join(dir, "stock.asar");
  const specsDir = join(dir, "specs");
  const outPath = join(dir, "out.asar");
  const { data } = makeArchive({ "js/a.js": "const marker = 'alphaMarkerOne';\n" });
  writeFileSync(stockPath, data);
  writeTree(specsDir, {
    "demo.spec.json": JSON.stringify({
      id: "demo",
      title: "Demo",
      risk: "low",
      files: [
        {
          path: "js/a.js",
          replacements: [{ find: "alphaMarkerOne", replace: "ALPHA", count: 1 }],
        },
      ],
    }),
  });
  const savedStock = process.env.CRAFTLAND_STOCK_ASAR;
  const savedStudio = process.env.CRAFTLAND_STUDIO_DIR;
  try {
    process.env.CRAFTLAND_STOCK_ASAR = stockPath;
    process.env.CRAFTLAND_STUDIO_DIR = join(dir, "studio");
    let res = collect();
    assert.equal(
      run(["build", "--specs", specsDir, "--out", outPath, "--no-syntax-check"], res.io),
      0,
      res.err.join("\n"),
    );
    assert.ok(existsSync(outPath));

    res = collect();
    assert.equal(
      run(["build", "--stock", stockPath, "--specs", specsDir, "--out", stockPath], res.io),
      1,
    );
    assert.ok(res.err.some((line) => line.includes("refusing to overwrite stock")));

    const studioDir = join(dir, "studio");
    fsMkdir(studioDir);
    res = collect();
    assert.equal(
      run(
        [
          "build",
          "--stock",
          stockPath,
          "--specs",
          specsDir,
          "--out",
          join(studioDir, "app.candidate.asar"),
          "--studio-dir",
          studioDir,
        ],
        res.io,
      ),
      1,
    );
    assert.ok(res.err.some((line) => line.includes("refusing to write candidate into the live")));
  } finally {
    if (savedStock === undefined) delete process.env.CRAFTLAND_STOCK_ASAR;
    else process.env.CRAFTLAND_STOCK_ASAR = savedStock;
    if (savedStudio === undefined) delete process.env.CRAFTLAND_STUDIO_DIR;
    else process.env.CRAFTLAND_STUDIO_DIR = savedStudio;
  }
});

function fsMkdir(path: string): void {
  const fs = require("node:fs") as typeof import("node:fs");
  fs.mkdirSync(path, { recursive: true });
}

test("CLI accept cow-test supports legacy command shape", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-cow-cli-"));
  const chunkPath = join(dir, "common~.js");
  const outPath = join(dir, "cow-test.mjs");
  writeFileSync(
    chunkPath,
    [
      "function Tt(e){return 0!==(e&8)}",
      "function Gt(e,t){return 0}",
      "function Rt(e,t){}",
      "class vt{static split(e){const __chunkArr=[];return n.i.EntityDataChunk.decode(e)}}",
    ].join("\n"),
  );
  const res = collect();
  assert.equal(
    run(["accept", "cow-test", "--chunk", chunkPath, "--out", outPath], res.io),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.startsWith("Tt len ")));
  const generated = readFileSync(outPath, "utf8");
  assert.ok(generated.includes("COW TEST PASS"));
  assert.ok(generated.includes("function Tt("));
  assert.ok(generated.includes("class vt{"));
});

test("CLI verify reports byte-identical stock", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-asar-verify-"));
  const archivePath = join(dir, "stock.asar");
  const { data } = makeArchive({ "a.txt": "hello\n" });
  const fs = require("node:fs") as typeof import("node:fs");
  fs.writeFileSync(archivePath, data);
  const { io, out } = collect();
  assert.equal(run(["verify", archivePath], io), 0);
  assert.ok(out.some((line) => line.includes("byte-identical")));
});

test("CLI refuses ADR-004 deny-listed specs", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-asar-deny-"));
  const stockPath = join(dir, "stock.asar");
  const specsDir = join(dir, "specs");
  const fs = require("node:fs") as typeof import("node:fs");
  const { data } = makeArchive({ "js/a.js": "cacheMarker\n" });
  fs.writeFileSync(stockPath, data);
  writeTree(specsDir, {
    "cache.spec.json": JSON.stringify({
      id: "cache-server-v2",
      title: "Cache",
      risk: "low",
      files: [{ path: "js/a.js", replacements: [{ find: "cacheMarker", replace: "x", count: 1 }] }],
    }),
  });
  const { io, err } = collect();
  assert.equal(
    run(["build", "--stock", stockPath, "--specs", specsDir, "--out", join(dir, "out.asar")], io),
    1,
  );
  assert.ok(err.some((line) => line.includes("cache-server-v2")));
});
