import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";

import {
  ASAR_PREAMBLE_SIZE,
  align4,
  buildAsar,
  extractBlobs,
  parseAsar,
  verifyUnchanged,
} from "../../src/asar/archive";
import { applyTextReplacements } from "../../src/asar/text";
import { makeArchive } from "../support/helpers";

function rawArchive(
  files: Record<string, { size: number; offset: string }>,
  payload: Buffer,
): Buffer {
  const json = Buffer.from(JSON.stringify({ files }), "utf8");
  const aligned = align4(json.length);
  const preamble = Buffer.alloc(ASAR_PREAMBLE_SIZE);
  preamble.writeUInt32LE(4, 0);
  preamble.writeUInt32LE(8 + aligned, 4);
  preamble.writeUInt32LE(aligned + 4, 8);
  preamble.writeUInt32LE(json.length, 12);
  return Buffer.concat([preamble, json, Buffer.alloc(aligned - json.length), payload]);
}

test("parse, extract and unchanged repack are stable", () => {
  const { data, blobs } = makeArchive({
    "a.txt": "alpha ANCHOR omega\n",
    "js/b.js": "function x(){return 'ANCHOR';}\n",
    "c.bin": Buffer.from([0, 1, 2, 3, 4, 5, 6, 7]),
  });
  const parsed = parseAsar(data);
  assert.equal(parsed.leaves.size, 3);
  const extracted = extractBlobs(parsed, data);
  for (const [path, expected] of blobs) {
    assert.deepEqual(extracted.get(path), expected);
  }
  assert.equal(verifyUnchanged(data), true);
});

test("replacement writes integrity only for replaced leaves", () => {
  const { data } = makeArchive({
    "a.txt": "alpha\n",
    "js/b.js": "const x = 'ANCHOR';\n",
    "c.bin": Buffer.from([1, 2, 3]),
  });
  const parsed = parseAsar(data);
  const blobs = extractBlobs(parsed, data);
  const replaced = applyTextReplacements(blobs.get("js/b.js") as Buffer, [
    { find: "ANCHOR", replace: "PATCHED", count: 1 },
  ]);
  const output = buildAsar(parsed, blobs, new Map([["js/b.js", replaced]]));
  const reparsed = parseAsar(output);
  const outBlobs = extractBlobs(reparsed, output);
  assert.deepEqual(outBlobs.get("js/b.js"), replaced);
  assert.equal(reparsed.leaves.get("js/b.js")?.integrity?.algorithm, "SHA256");
  assert.equal(reparsed.leaves.get("a.txt")?.integrity, undefined);
  assert.equal(reparsed.leaves.get("c.bin")?.integrity, undefined);
});

test("parse accepts a zero-size leaf sharing an offset with the next leaf", () => {
  const data = rawArchive(
    {
      "empty.txt": { size: 0, offset: "0" },
      "data.txt": { size: 3, offset: "0" },
    },
    Buffer.from("abc"),
  );
  const parsed = parseAsar(data);
  assert.equal(parsed.leaves.size, 2);
  const blobs = extractBlobs(parsed, data);
  assert.equal(blobs.get("empty.txt")?.length, 0);
  assert.equal(blobs.get("data.txt")?.toString("utf8"), "abc");
});

test("parse rejects truncated and gapped archives", () => {
  const valid = makeArchive({ "a.txt": "alpha", "b.txt": "beta" }).data;
  assert.throws(() => parseAsar(valid.subarray(0, valid.length - 1)), /exceeds file data/);
  assert.throws(() => parseAsar(valid.subarray(0, ASAR_PREAMBLE_SIZE - 1)), /too small/);
  const gapped = rawArchive(
    {
      "a.txt": { size: 1, offset: "0" },
      "b.txt": { size: 1, offset: "2" },
    },
    Buffer.from("abcd"),
  );
  assert.throws(() => parseAsar(gapped), /non-contiguous layout/);
});

test("text replacement enforces exact count and cumulative order", () => {
  const input = Buffer.from("alpha ANCHOR omega ANCHOR\n");
  assert.throws(
    () => applyTextReplacements(input, [{ find: "ANCHOR", replace: "X" }]),
    /expected 1/,
  );
  const output = applyTextReplacements(input, [{ find: "ANCHOR", replace: "X", count: 2 }]);
  assert.equal(output.toString("utf8"), "alpha X omega X\n");
  const cumulative = applyTextReplacements(Buffer.from("a b"), [
    { find: "a", replace: "b" },
    { find: "b b", replace: "c" },
  ]);
  assert.equal(cumulative.toString("utf8"), "c");
  assert.throws(
    () => applyTextReplacements(Buffer.from("x"), [{ find: "", replace: "y" }]),
    /empty/,
  );
});

test("stock archive, when available, repacks byte-identically", (t) => {
  const candidate =
    process.env.FC_TRACK_B_STOCK ??
    join(process.cwd(), "..", "evidence", "track-b", "stock", "app-50f8678c.asar");
  if (!existsSync(candidate)) {
    t.skip("stock archive not available; set FC_TRACK_B_STOCK");
    return;
  }
  const data = readFileSync(candidate);
  const parsed = parseAsar(data);
  assert.ok(parsed.leaves.size > 100);
  assert.equal(verifyUnchanged(data), true);
});
