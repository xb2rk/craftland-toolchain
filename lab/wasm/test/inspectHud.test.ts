import assert from "node:assert/strict";
import test from "node:test";

import { inspectHud } from "../src/inspectHud";
import { makeWasm } from "./fixtures";

test("inspectHud decodes direct calls and names them from symbols", () => {
  const data = makeWasm([0x10, 0, 0x1a, 0x41, 7]);
  const rows = inspectHud(data, ["clock", "", "run"], new Set([1]));
  assert.deepEqual(rows, [
    {
      id: 1,
      length: 7,
      calls: [[0, 1, "clock"]],
    },
  ]);
});

test("inspectHud ignores unselected functions and refuses unknown opcodes", () => {
  const data = makeWasm([0x10, 0, 0x1a, 0x41, 7]);
  assert.deepEqual(inspectHud(data, ["clock", "", "run"], new Set([2])), []);
  assert.throws(
    () => inspectHud(makeWasm([0xd0, 0x70, 0x1a, 0x41, 7]), ["clock", "", "run"], new Set([1])),
    /unsupported opcode 208/,
  );
});
