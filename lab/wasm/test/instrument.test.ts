import assert from "node:assert/strict";
import test from "node:test";

import {
  editorSourceHash,
  editorTargets,
  gameSourceHash,
  gameTargets,
  instrument,
} from "../src/instrument";
import { hash } from "../src/wasm";
import { makeWasm } from "./fixtures";

function exportNames(data: Buffer): string[] {
  return WebAssembly.Module.exports(new WebAssembly.Module(data as any)).map((item) => item.name);
}

test("instrument adds timing globals and keeps the original export prefix", () => {
  const input = makeWasm();
  const pinned = hash(input);
  const out = instrument(input, pinned, { 1: "run" });
  assert.notEqual(out.equals(input), true);
  assert.deepEqual(exportNames(out), ["run", "fc_active", "fc_ms_run", "fc_n_run"]);
  assert.deepEqual(WebAssembly.Module.imports(new WebAssembly.Module(out as any)), [
    { module: "env", name: "emscripten_get_now", kind: "function" },
  ]);
  assert.equal(hash(input), pinned, "input is never mutated");
});

test("instrument exclusive/ranges adds self and range metrics", () => {
  const input = makeWasm();
  const out = instrument(input, hash(input), { 1: "run" }, true, true);
  assert.deepEqual(exportNames(out), [
    "run",
    "fc_active",
    "fc_total",
    "fc_ms_run",
    "fc_n_run",
    "fc_self_run",
    "fc_first_run",
    "fc_last_run",
    "fc_peak_run",
  ]);
});

test("instrument rejects a wrong pin and unknown target counts", () => {
  const input = makeWasm();
  assert.throws(() => instrument(input, "0".repeat(64), { 1: "run" }), /Unsupported WASM build/);
  assert.throws(() => instrument(input, hash(input), { 1: "run", 99: "missing" }));
});

test("pinned hashes and target maps match the old lab tools", () => {
  assert.equal(
    editorSourceHash,
    "8e069aa3b6be5f35ebbd8e3794cee11ccbc22c980707da737def195d97fd2758",
  );
  assert.equal(gameSourceHash, "b2ef54b75b61bfa57202c9bada33429f35bf3935baa4ee54bd51aea745c089b9");
  assert.deepEqual(editorTargets, {
    65599: "localPosition",
    65606: "localEuler",
    65618: "localScale",
    73229: "userData",
    57000: "scene",
  });
  assert.deepEqual(gameTargets, { 152686: "createWidget" });
});
