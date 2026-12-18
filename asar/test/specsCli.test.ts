import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { run } from "../src/cli";
import { findSha256 } from "../src/specs/anchor";
import { makeArchive } from "./helpers";

function collect() {
  const out: string[] = [];
  const err: string[] = [];
  return {
    io: { stdout: (line: string) => out.push(line), stderr: (line: string) => err.push(line) },
    out,
    err,
  };
}

const DUP_LITERAL = "DUPLICATE_LITERAL_LONG_ENOUGH_1";
const loaderSpec = JSON.stringify({
  format: 1,
  id: "loader",
  title: "loader",
  risk: "low",
  files: [
    {
      path: "js/main.js",
      replacements: [{ find: DUP_LITERAL, replace: "patched", count: 1 }],
    },
  ],
});

test("specs stage/audit and build gates work together on a synthetic catalog", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-specs-cli-"));
  try {
    const stockFile = join(dir, "stock.asar");
    writeFileSync(
      stockFile,
      makeArchive({
        "js/main.js": `const s = '${DUP_LITERAL}';`,
        "js/extra.js": `const d = '${DUP_LITERAL}';`,
      }).data,
    );
    const master = join(dir, "master");
    mkdirSync(join(master, "trials"), { recursive: true });
    writeFileSync(join(master, "loader.spec.json"), loaderSpec);
    writeFileSync(
      join(master, "active.json"),
      JSON.stringify({ selected: ["loader"] }),
    );
    writeFileSync(
      join(master, "trials", "trial.spec.json"),
      JSON.stringify({
        format: 1,
        id: "trial-x",
        title: "trial",
        risk: "low",
        files: [
          {
            path: "js/extra.js",
            replacements: [{ find: DUP_LITERAL, replace: "X", count: 1 }],
          },
        ],
      }),
    );
    const staging = join(dir, "staging");
    let res = collect();
    assert.equal(
      run(["specs", "stage", "--specs", master, "--out", staging], res.io),
      0,
      res.err.join("\n"),
    );
    assert.ok(res.out.some((line) => line.startsWith("staged spec catalog:")));
    assert.equal(existsSync(join(staging, "loader.spec.json")), true);
    assert.equal(existsSync(join(staging, "trial.spec.json")), true);
    assert.equal(existsSync(join(staging, "active.json")), true);

    res = collect();
    assert.equal(
      run(["specs", "audit", "--stock", stockFile, "--specs", staging], res.io),
      0,
      res.err.join("\n"),
    );
    assert.ok(res.out.some((line) => line.includes("1 selected, 1 skipped")));
    assert.ok(res.out.some((line) => line === "audit problems: 0"));

    res = collect();
    assert.equal(
      run(["specs", "stage", "--specs", master], res.io),
      1,
    );
    assert.match(res.err.join("\n"), /specs stage requires --specs and --out/);

    // Staging without a loader spec fails catalog validation.
    const broken = join(dir, "broken");
    mkdirSync(broken);
    res = collect();
    assert.equal(run(["specs", "stage", "--specs", broken, "--out", join(dir, "broken-out")], res.io), 1);
    assert.match(res.err.join("\n"), /loader spec missing in staging/);

    // --strict-dupes refuses unlallowlisted duplicates; default build succeeds.
    const outDefault = join(dir, "out-default.asar");
    const outStrict = join(dir, "out-strict.asar");
    res = collect();
    assert.equal(
      run(
        [
          "build",
          "--stock",
          stockFile,
          "--specs",
          staging,
          "--out",
          outDefault,
          "--only",
          "loader",
          "--no-syntax-check",
        ],
        res.io,
      ),
      0,
      res.err.join("\n"),
    );
    assert.ok(res.out.some((line) => line.includes("active spec set: 1 spec(s) selected")));
    assert.ok(existsSync(outDefault));

    res = collect();
    assert.equal(
      run(
        [
          "build",
          "--stock",
          stockFile,
          "--specs",
          staging,
          "--out",
          outStrict,
          "--only",
          "loader",
          "--strict-dupes",
          "--no-syntax-check",
        ],
        res.io,
      ),
      1,
    );
    assert.match(res.err.join("\n"), /--strict-dupes: .*dupscan-allowlist/);
    assert.equal(existsSync(outStrict), false);

    // --strict-signatures requires signatures.json.
    res = collect();
    assert.equal(
      run(
        [
          "build",
          "--stock",
          stockFile,
          "--specs",
          staging,
          "--out",
          outStrict,
          "--only",
          "loader",
          "--strict-signatures",
          "--no-syntax-check",
        ],
        res.io,
      ),
      1,
    );
    assert.match(res.err.join("\n"), /--strict-signatures set but no signatures\.json/);

    // Allowlisting the duplicate makes strict-dupes pass.
    writeFileSync(
      join(staging, "dupscan-allowlist.json"),
      JSON.stringify({
        entries: [
          {
            specId: "loader",
            path: "js/main.js",
            findSha256: findSha256(DUP_LITERAL),
            candidateChunk: "js/extra.js",
            reason: "synthetic test",
          },
        ],
      }),
    );
    const outStrict2 = join(dir, "out-strict2.asar");
    res = collect();
    assert.equal(
      run(
        [
          "build",
          "--stock",
          stockFile,
          "--specs",
          staging,
          "--out",
          outStrict2,
          "--only",
          "loader",
          "--strict-dupes",
          "--no-syntax-check",
        ],
        res.io,
      ),
      0,
      res.err.join("\n"),
    );
    assert.ok(existsSync(outStrict2));
    assert.ok(res.out.some((line) => line.includes("0 unallowlisted")));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
