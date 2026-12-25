import assert from "node:assert/strict";
import test from "node:test";

import { AsarFormatError, buildAsar, extractBlobs, parseAsar } from "../../src/asar/archive";
import { makeArchive } from "../support/helpers";

function mulberry32(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function randomInt(rand: () => number, maxExclusive: number): number {
  return Math.floor(rand() * maxExclusive);
}

function makeBaseArchive(): Buffer {
  return makeArchive({
    "a.txt": "alpha ANCHOR omega\n",
    "js/nested/b.js": "export const answer = 42;\n",
    "bin/blob.dat": Buffer.from(Array.from({ length: 48 }, (_, index) => index)),
  }).data;
}

/**
 * Exercise the codec invariant: parse either rejects with
 * AsarFormatError or yields a lossless extract/rebuild/reparse cycle.
 */
function exerciseArchive(data: Buffer): boolean {
  let parsed;
  try {
    parsed = parseAsar(data);
  } catch (err) {
    assert.ok(
      err instanceof AsarFormatError,
      `expected AsarFormatError, got ${err instanceof Error ? err.stack : String(err)}`,
    );
    return false;
  }
  const blobs = extractBlobs(parsed, data);
  const rebuilt = buildAsar(parsed, blobs);
  const reparsed = parseAsar(rebuilt);
  const rebuiltBlobs = extractBlobs(reparsed, rebuilt);
  assert.deepEqual([...rebuiltBlobs.keys()].sort(), [...blobs.keys()].sort());
  for (const [path, blob] of blobs) {
    assert.deepEqual(rebuiltBlobs.get(path), blob, `rebuilt leaf differs: ${path}`);
  }
  return true;
}

function mutate(base: Buffer, rand: () => number): Buffer {
  const copy = Buffer.from(base);
  const mode = randomInt(rand, 9);
  switch (mode) {
    case 0: {
      return copy.subarray(0, randomInt(rand, copy.length));
    }
    case 1: {
      const start = randomInt(rand, copy.length);
      const end = start + randomInt(rand, copy.length - start + 1);
      return Buffer.concat([copy.subarray(0, start), copy.subarray(end)]);
    }
    case 2: {
      const pos = randomInt(rand, copy.length);
      copy[pos] = (copy[pos] as number) ^ (1 << randomInt(rand, 8));
      return copy;
    }
    case 3: {
      const pos = randomInt(rand, copy.length);
      const count = Math.min(1 + randomInt(rand, 4), copy.length - pos);
      for (let i = 0; i < count; i++) {
        copy[pos + i] = randomInt(rand, 256);
      }
      return copy;
    }
    case 4: {
      const pos = randomInt(rand, copy.length - 3);
      copy.writeUInt32LE(randomInt(rand, 0x1_0000_0000) >>> 0, pos);
      return copy;
    }
    case 5: {
      const pos = randomInt(rand, copy.length + 1);
      const junk = Buffer.from(
        Array.from({ length: 1 + randomInt(rand, 8) }, () => randomInt(rand, 256)),
      );
      return Buffer.concat([copy.subarray(0, pos), junk, copy.subarray(pos)]);
    }
    case 6: {
      copy.writeUInt32LE(randomInt(rand, 0x1_0000_0000) >>> 0, 12);
      return copy;
    }
    case 7: {
      const headerSize = base.readUInt32LE(12);
      const headerEnd = Math.min(base.length, 16 + headerSize);
      if (headerEnd <= 16) {
        return copy;
      }
      const pos = 16 + randomInt(rand, headerEnd - 16);
      copy[pos] = randomInt(rand, 256);
      return copy;
    }
    default: {
      const extra = Buffer.from(
        Array.from({ length: randomInt(rand, 32) }, () => randomInt(rand, 256)),
      );
      return Buffer.concat([copy, extra]);
    }
  }
}

test("deterministic mutation corpus never crashes the ASAR codec", () => {
  const base = makeBaseArchive();
  const seeds = [0x5eed_1234, 0x0bad_f00d, 42];
  let parsedCount = 0;
  let rejectedCount = 0;
  for (const seed of seeds) {
    const rand = mulberry32(seed);
    for (let i = 0; i < 600; i++) {
      if (exerciseArchive(mutate(base, rand))) {
        parsedCount++;
      } else {
        rejectedCount++;
      }
    }
  }
  assert.ok(parsedCount > 0, "mutation corpus never produced a parseable archive");
  assert.ok(rejectedCount > 0, "mutation corpus never produced a rejected archive");
});

test("every truncation of a valid archive is rejected cleanly", () => {
  const base = makeBaseArchive();
  for (let cut = 0; cut < base.length; cut++) {
    assert.equal(exerciseArchive(base.subarray(0, cut)), false, `truncation at ${cut}`);
  }
});

test("fixed tiny malformed seeds are rejected with AsarFormatError", () => {
  for (const seed of [Buffer.alloc(0), Buffer.alloc(4), Buffer.alloc(16)]) {
    assert.throws(() => parseAsar(seed), AsarFormatError);
  }
});
