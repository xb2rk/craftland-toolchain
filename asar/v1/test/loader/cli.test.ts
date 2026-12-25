import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import test from "node:test";

import { extractBlobs, parseAsar } from "../../src/asar/archive";
import { run } from "../../src/cli";
import { makeArchive, writeTree } from "../support/helpers";

const DIST_ROOT = resolve(__dirname, "..", "..");
const RUNTIME_ROOT = join(DIST_ROOT, "runtime");

function collect() {
  const out: string[] = [];
  const err: string[] = [];
  return {
    io: { stdout: (line: string) => out.push(line), stderr: (line: string) => err.push(line) },
    out,
    err,
  };
}

function stockPath(): string | null {
  const candidate =
    process.env.FC_TRACK_B_STOCK ??
    join(process.cwd(), "..", "evidence", "track-b", "stock", "app-50f8678c.asar");
  return existsSync(candidate) ? candidate : null;
}

test("loader CLI end-to-end on stock: gen-spec, verify-anchors, build, verify-candidate", (t) => {
  const stock = stockPath();
  if (!stock) {
    t.skip("stock archive not available; set FC_TRACK_B_STOCK");
    return;
  }
  const dir = mkdtempSync(join(tmpdir(), "craftland-loader-cli-"));
  const specPath = join(dir, "loader.spec.json");
  const outDir = join(dir, "out");
  const candidate = join(outDir, "app.candidate.asar");
  const report = join(outDir, "report.json");
  const studioDir = join(dir, "fake-studio");

  let res = collect();
  assert.equal(
    run(["loader", "gen-spec", "--runtime", RUNTIME_ROOT, "--out", specPath], res.io),
    0,
    res.err.join("\n"),
  );
  const spec = JSON.parse(readFileSync(specPath, "utf8"));
  assert.equal(spec.id, "loader");
  assert.equal(spec.files.length, 4);

  res = collect();
  assert.equal(
    run(["loader", "gen-spec", "--loader-dir", RUNTIME_ROOT, "--out", specPath, "--check"], res.io),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.includes("is up to date")));

  // --check fails when the committed spec is stale and leaves it untouched.
  const stalePath = join(dir, "stale.spec.json");
  writeFileSync(stalePath, "{}\n");
  res = collect();
  assert.equal(
    run(
      ["loader", "gen-spec", "--loader-dir", RUNTIME_ROOT, "--out", stalePath, "--check"],
      res.io,
    ),
    1,
  );
  assert.match(res.err.join("\n"), /stale: .*does not match snippets/);
  assert.equal(readFileSync(stalePath, "utf8"), "{}\n");

  res = collect();
  assert.equal(
    run(["loader", "verify-anchors", "--stock", stock, "--spec", specPath], res.io),
    0,
    res.out.join("\n"),
  );
  assert.ok(res.out.some((line) => line.startsWith("ANCHOR VERIFY OK")));
  assert.ok(res.out.some((line) => line.includes("target_count=1 expected=1 global_js_count=1")));

  // Legacy alias `loader anchors` resolves to the same verifier.
  res = collect();
  assert.equal(
    run(["loader", "anchors", "--stock", stock, "--spec", specPath], res.io),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.startsWith("ANCHOR VERIFY OK")));

  res = collect();
  assert.equal(
    run(
      [
        "loader",
        "build",
        "--stock",
        stock,
        "--spec",
        specPath,
        "--out",
        candidate,
        "--output-dir",
        outDir,
        "--studio-dir",
        studioDir,
      ],
      res.io,
    ),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.startsWith("unchanged repack == stock: true")));
  assert.ok(res.out.some((line) => line.includes("PATCH BUILD OK")));
  assert.ok(statSync(candidate).size > 71_000_000);

  const candData = readFileSync(candidate);
  const candParsed = parseAsar(candData);
  const candBlobs = extractBlobs(candParsed, candData);
  assert.ok(candBlobs.get("background.js")!.toString("utf8").includes("__patchLoaderMainV2"));
  assert.equal(existsSync(join(outDir, "extracted", "background.js")), true);

  res = collect();
  assert.equal(
    run(
      [
        "loader",
        "verify-candidate",
        "--stock",
        stock,
        "--candidate",
        candidate,
        "--spec",
        specPath,
        "--output-dir",
        outDir,
        "--report",
        report,
      ],
      res.io,
    ),
    0,
    res.out.join("\n"),
  );
  assert.ok(res.out.some((line) => line.startsWith("VERIFY-CANDIDATE2 OK")));
  // Legacy alias `loader verify` resolves to the same verifier.
  res = collect();
  assert.equal(
    run(
      [
        "loader",
        "verify",
        "--stock",
        stock,
        "--candidate",
        candidate,
        "--spec",
        specPath,
        "--output-dir",
        outDir,
        "--report",
        report,
      ],
      res.io,
    ),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.startsWith("VERIFY-CANDIDATE2 OK")));
  const parsedReport = JSON.parse(readFileSync(report, "utf8"));
  assert.equal(parsedReport.ok, true);
  assert.deepEqual(parsedReport.failures, []);
  assert.equal(parsedReport.differing_leaves.length, 4);
  assert.equal(parsedReport.node_checks.length, 4);
  assert.ok(parsedReport.checks.every((check: { ok: boolean }) => check.ok));
});

test("loader build refuses non-loader specs and destinations inside the live dir", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-loader-guard-"));
  const { data } = makeArchive({ "background.js": "(()=>{window.x=1;})();\n" });
  const stock = join(dir, "stock.asar");
  writeFileSync(stock, data);
  const specPath = join(dir, "other.spec.json");
  writeTree(dir, {
    "other.spec.json": JSON.stringify({
      id: "other",
      title: "Other",
      risk: "low",
      files: [
        {
          path: "background.js",
          replacements: [{ find: "window.x=1", replace: "window.x=2", count: 1 }],
        },
      ],
    }),
  });
  const res = collect();
  assert.equal(
    run(
      ["loader", "build", "--stock", stock, "--spec", specPath, "--out", join(dir, "out.asar")],
      res.io,
    ),
    1,
  );
  assert.ok(res.err.some((line) => line.includes("refuses non-loader spec id")));

  const loaderSpec = join(dir, "loader.spec.json");
  writeTree(dir, {
    "loader.spec.json": JSON.stringify({
      id: "loader",
      title: "Loader",
      risk: "medium",
      files: [
        {
          path: "background.js",
          replacements: [{ find: "(()=>{", replace: "(()=>{/*snippet*/", count: 1 }],
        },
      ],
    }),
  });
  const studioDir = join(dir, "studio");
  mkdirSync(studioDir, { recursive: true });
  const liveOut = join(studioDir, "app.candidate.asar");
  const res2 = collect();
  assert.equal(
    run(
      [
        "loader",
        "build",
        "--stock",
        stock,
        "--spec",
        loaderSpec,
        "--out",
        liveOut,
        "--output-dir",
        studioDir,
        "--studio-dir",
        studioDir,
      ],
      res2.io,
    ),
    1,
  );
  assert.ok(
    res2.err.some((line) => line.includes("refusing to write candidate into the live install dir")),
  );
});

test("loader verify-candidate fails when the candidate differs outside the spec", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-loader-verify-"));
  const stockSpec = {
    "background.js":
      "(()=>{var __webpack_modules__={199:(e,t,n)=>{console.log(1);}};console.log(__webpack_modules__);})();\n",
    "other.js": "console.log('other');\n",
  };
  const { data: stockData } = makeArchive(stockSpec);
  const stock = join(dir, "stock.asar");
  writeFileSync(stock, stockData);

  const specPath = join(dir, "loader.spec.json");
  const anchor = "(()=>{var __webpack_modules__={199:(e,t,n)=>{";
  const snippet =
    "/*__patchLoaderMainV2;_patchmods;manifest.json;DISABLE;manifest unparseable;main: no _patchmods manifest found;main: DISABLE present;wrapProtocol*/";
  writeTree(dir, {
    "loader.spec.json": JSON.stringify({
      id: "loader",
      title: "Loader",
      risk: "medium",
      files: [
        {
          path: "background.js",
          replacements: [{ find: anchor, replace: `${snippet};${anchor}`, count: 1 }],
        },
      ],
    }),
  });
  const candidate = join(dir, "candidate.asar");
  const buildRes = collect();
  assert.equal(
    run(
      [
        "loader",
        "build",
        "--stock",
        stock,
        "--spec",
        specPath,
        "--out",
        candidate,
        "--output-dir",
        dir,
        "--no-extract",
      ],
      buildRes.io,
    ),
    0,
    buildRes.err.join("\n"),
  );
  const goodRes = collect();
  assert.equal(
    run(
      [
        "loader",
        "verify-candidate",
        "--stock",
        stock,
        "--candidate",
        candidate,
        "--spec",
        specPath,
        "--output-dir",
        dir,
      ],
      goodRes.io,
    ),
    0,
    goodRes.out.join("\n"),
  );

  // Tamper with an unrelated leaf: verification must fail and write the report.
  const tampered = join(dir, "tampered.asar");
  const { data: tamperedData } = makeArchive({
    ...stockSpec,
    "other.js": "console.log('tampered');\n",
  });
  writeFileSync(tampered, tamperedData);
  const badRes = collect();
  const report = join(dir, "bad-report.json");
  assert.equal(
    run(
      [
        "loader",
        "verify-candidate",
        "--stock",
        stock,
        "--candidate",
        tampered,
        "--spec",
        specPath,
        "--output-dir",
        dir,
        "--report",
        report,
      ],
      badRes.io,
    ),
    1,
  );
  const parsed = JSON.parse(readFileSync(report, "utf8"));
  assert.equal(parsed.ok, false);
  assert.ok(parsed.failures.some((failure: string) => failure.includes("leaf diff == expected")));
});

test("loader sync CLI returns exit 2 for usage errors and 0 for dry-run", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-loader-sync-cli-"));
  const source = join(dir, "runtime");
  writeTree(source, {
    "manifest.json": JSON.stringify({
      version: 1,
      stockPackage: "1.20.4813431",
      modules: [{ id: "warn-off", file: "modules/warn-off.js", contexts: ["renderer"] }],
    }),
    "modules/warn-off.js": "module.exports = function () {};\n",
  });
  const dest = join(dir, "staging", "_patchmods");
  const res = collect();
  assert.equal(
    run(
      ["loader", "sync", "--source", source, "--dest", dest, "--live-install", join(dir, "studio")],
      res.io,
    ),
    0,
    res.err.join("\n"),
  );
  assert.ok(res.out.some((line) => line.includes("DRY-RUN: no files written")));
  assert.equal(existsSync(dest), false);

  const liveRes = collect();
  assert.equal(
    run(
      [
        "loader",
        "sync",
        "--source",
        source,
        "--dest",
        join(dir, "studio", "_patchmods"),
        "--live-install",
        join(dir, "studio"),
      ],
      liveRes.io,
    ),
    2,
  );
  assert.ok(liveRes.err.some((line) => line.includes("refusing destination inside the live")));
});
