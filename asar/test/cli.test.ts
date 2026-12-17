import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { extractBlobs, parseAsar } from "../src/asar/archive";
import { run } from "../src/cli";
import { makeArchive, writeTree } from "./helpers";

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
