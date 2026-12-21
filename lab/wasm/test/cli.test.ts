import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { run } from "../src/cli";
import { hash } from "../src/wasm";
import { makeWasm } from "./fixtures";

function collect() {
  const out: string[] = [];
  const err: string[] = [];
  return {
    io: { stdout: (line: string) => out.push(line), stderr: (line: string) => err.push(line) },
    out,
    err,
  };
}

test("lab-wasm CLI hash/inspect-hud and usage errors", () => {
  const dir = mkdtempSync(join(tmpdir(), "craftland-lab-wasm-"));
  try {
    const input = join(dir, "input.wasm");
    const symbols = join(dir, "symbols.json");
    writeFileSync(input, makeWasm([0x10, 0, 0x1a, 0x41, 7]));
    writeFileSync(symbols, JSON.stringify(["clock", "", "run"]));
    let res = collect();
    assert.equal(run(["hash", "--input", input], res.io), 0);
    assert.equal(res.out[0], hash(readFileSync(input)));

    res = collect();
    assert.equal(
      run(["inspect-hud", "--input", input, "--symbols", symbols, "--select", "1"], res.io),
      0,
      res.err.join("\n"),
    );
    assert.deepEqual(JSON.parse(res.out[0] as string), {
      id: 1,
      length: 7,
      calls: [[0, 1, "clock"]],
    });

    res = collect();
    assert.equal(run(["inspect-hud", "--input", input, "--symbols", symbols], res.io), 1);
    assert.match(res.err.join("\n"), /requires at least one --select/);

    res = collect();
    assert.equal(run(["profile-editor", "--input", input], res.io), 1);
    assert.match(res.err.join("\n"), /requires --input and --out/);

    res = collect();
    assert.equal(run([], res.io), 0);
    assert.ok(res.out.some((line) => line.includes("pinned editor")));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
