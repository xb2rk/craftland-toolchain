import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { extractCowFn, generateCowTest } from "../../../src/accept/cow";

test("generateCowTest extracts fixture functions and writes harness markers", () => {
  const chunk = [
    "function Tt(e){return 0!==(e&8)}",
    "function Gt(e,t){return 0}",
    "function Rt(e,t){}",
    "class vt{static split(e){const __chunkArr=[];return n.i.EntityDataChunk.decode(e)}}",
  ].join("\n");
  const dir = mkdtempSync(join(tmpdir(), "craftland-cow-"));
  const chunkPath = join(dir, "common~.js");
  const outPath = join(dir, "cow-test.mjs");
  writeFileSync(chunkPath, chunk);
  const lines: string[] = [];
  generateCowTest(chunkPath, outPath, (line) => lines.push(line));
  const generated = readFileSync(outPath, "utf8");
  for (const want of ["function Tt(", "class vt{", "__chunkArr", "COW TEST PASS", "splitStock"]) {
    assert.ok(generated.includes(want), `generated cow test missing ${want}`);
  }
  assert.ok(lines.some((line) => line.startsWith("Tt len ")));
  assert.ok(lines.some((line) => line.includes("wrote ")));

  // Missing vt marker must error and leave no partial output.
  const badChunk = join(dir, "bad.js");
  const badOut = join(dir, "bad.mjs");
  writeFileSync(badChunk, "function Tt(e){}\n");
  assert.throws(() => generateCowTest(badChunk, badOut), /marker not found/);
  assert.equal(existsSync(badOut), false);
});

test("extractCowFn handles nested braces and quoted braces", () => {
  const text = 'prefix function Fn(e){if(e){const s="{x}";return s}return "}"}\nconst after=1;';
  assert.equal(
    extractCowFn(text, "function Fn("),
    'function Fn(e){if(e){const s="{x}";return s}return "}"}',
  );
  assert.throws(() => extractCowFn(text, "function Missing("), /marker not found/);
  assert.throws(() => extractCowFn("function Fn(e){", "function Fn("), /no end/);
});
