import assert from "node:assert/strict";

import { cat, extended, hash, reader, sized, u } from "./wasm";

/**
 * Build a separate timing-only copy of a pinned Studio wasm module.
 * Original functions keep their public indices and signatures. New
 * instrumented bodies live at the tail, so existing direct calls and
 * table entries need no edits.
 */

export const editorSourceHash =
  "8e069aa3b6be5f35ebbd8e3794cee11ccbc22c980707da737def195d97fd2758";

// OB56 retarget (2026-12-16): subset of OB55 labels re-identified by name
// in OB56 symbols; remaining OB55 labels were not re-identifiable by name in
// the OB56 symbol tables (trial worktree, pending full re-derivation).
export const editorTargets: Record<number, string> = {
  65599: "localPosition",
  65606: "localEuler",
  65618: "localScale",
  73229: "userData",
  57000: "scene",
};

export const gameSourceHash =
  "b2ef54b75b61bfa57202c9bada33429f35bf3935baa4ee54bd51aea745c089b9";

export const gameTargets: Record<number, string> = {
  152686: "createWidget",
};

export interface RangeMetrics {
  first: number;
  last: number;
  peak: number;
}

export function timedBody(
  id: number,
  args: number,
  clock: number,
  ms: number,
  count: number,
  enabled: number,
  total: number | undefined,
  self: number | undefined,
  range: RangeMetrics | undefined,
): Buffer {
  // Place the original result below the measurement operands on the stack.
  const start = u(args);
  const elapsed = cat([0x10], u(clock), [0x20], start, [0xa1]); // now - start
  const invoke = cat(
    ...Array.from({ length: args }, (_, j) => cat([0x20], u(j))),
    [0x10],
    u(id),
  );
  // Subtract the sum of all timed descendants' self time exactly once.
  // Untimed child work stays attributed to the nearest timed ancestor.
  const track = total !== undefined;
  const base = u(args + 1);
  const duration = u(args + 2);
  return cat(
    [1, track ? 3 : 1, 0x7c],
    // No clock or counter updates outside UI preview dispatch.
    [0x23],
    u(enabled),
    [0x45, 0x04, 0x40],
    invoke,
    [0x0f, 0x0b],
    track ? cat([0x23], u(total!), [0x21], base) : [],
    [0x10],
    u(clock),
    [0x21],
    start,
    range
      ? cat(
          [0x23],
          u(range.first),
          [0x44, 0, 0, 0, 0, 0, 0, 0, 0, 0x61, 0x04, 0x40, 0x20],
          start,
          [0x24],
          u(range.first),
          [0x0b],
        )
      : [],
    invoke,
    [0x23],
    u(ms),
    elapsed,
    track ? cat([0x22], duration!) : [],
    [0xa0, 0x24],
    u(ms),
    track
      ? cat(
          [0x23],
          u(self!),
          [0x20],
          duration!,
          [0x23],
          u(total!),
          [0x20],
          base,
          [0xa1, 0xa1, 0xa0, 0x24],
          u(self!),
          [0x20],
          base,
          [0x20],
          duration!,
          [0xa0, 0x24],
          u(total!),
        )
      : [],
    range
      ? cat(
          [0x23],
          u(range.last),
          [0x20],
          duration!,
          [0xa5, 0x24],
          u(range.peak),
          [0x20],
          start,
          [0x20],
          duration!,
          [0xa0, 0x24],
          u(range.last!),
        )
      : [],
    [0x23],
    u(count),
    [0x41, 1, 0x6a, 0x24],
    u(count),
    [0x0b],
  );
}

export function instrument(
  input: Buffer,
  pinned: string,
  targets: Record<number, string>,
  exclusive = false,
  ranges = false,
): Buffer {
  assert(!ranges || exclusive);
  assert.equal(hash(input), pinned, "Unsupported WASM build");
  const original = new WebAssembly.Module(input as any);
  const imports = WebAssembly.Module.imports(original);
  assert(imports.every((item) => item.kind === "function"));
  const clock = imports.findIndex(
    (item) => item.module === "env" && item.name === "emscripten_get_now",
  );
  assert(clock >= 0);
  const inputReader = reader(input);
  const header = inputReader.take(8);
  const sectionMap = new Map<number, Buffer>();
  while (inputReader.remaining()) {
    const id = inputReader.take(1)[0] as number;
    assert(!sectionMap.has(id));
    sectionMap.set(id, inputReader.block());
  }
  const types = reader(sectionMap.get(1) as Buffer);
  const params: number[] = [];
  for (let i = types.num(); i > 0; i--) {
    assert.equal(types.take(1)[0], 0x60);
    params.push(types.block().length);
    types.block();
  }
  const functions = reader(sectionMap.get(3) as Buffer);
  const code = reader(sectionMap.get(10) as Buffer);
  const n = functions.num();
  const base = imports.length;
  const globalBase = reader(sectionMap.get(6) as Buffer).num();
  assert.equal(code.num(), n);
  const globals: Buffer[] = [];
  const exports: Buffer[] = [];
  const added: Buffer[] = [];
  const newTypes: Buffer[] = [];
  const bodies: Buffer[] = [];
  function metric(name: string, decl: number[]): number {
    const id = globalBase + globals.length;
    globals.push(Buffer.from(decl));
    exports.push(cat(sized(Buffer.from(name)), [3], u(id)));
    return id;
  }
  const enabled = metric("fc_active", [0x7f, 1, 0x41, 0, 0x0b]);
  const double = (name: string): number =>
    metric(name, [0x7c, 1, 0x44, 0, 0, 0, 0, 0, 0, 0, 0, 0x0b]);
  const total = exclusive ? double("fc_total") : undefined;
  for (let i = 0; i < n; i++) {
    const type = functions.num();
    const body = code.block();
    const name = targets[i + base];
    if (!name) {
      bodies.push(sized(body));
      continue;
    }
    const ms = metric(`fc_ms_${name}`, [0x7c, 1, 0x44, 0, 0, 0, 0, 0, 0, 0, 0, 0x0b]);
    const count = metric(`fc_n_${name}`, [0x7f, 1, 0x41, 0, 0x0b]);
    const self = exclusive ? double(`fc_self_${name}`) : undefined;
    const range: RangeMetrics | undefined = ranges
      ? {
          first: double(`fc_first_${name}`),
          last: double(`fc_last_${name}`),
          peak: double(`fc_peak_${name}`),
        }
      : undefined;
    bodies.push(
      sized(
        timedBody(
          base + n + added.length,
          params[type] as number,
          clock,
          ms,
          count,
          enabled,
          total,
          self,
          range,
        ),
      ),
    );
    added.push(sized(body));
    newTypes.push(u(type));
  }
  assert.equal(added.length, Object.keys(targets).length);
  sectionMap.set(3, extended(sectionMap.get(3) as Buffer, newTypes));
  sectionMap.set(6, extended(sectionMap.get(6) as Buffer, globals));
  sectionMap.set(7, extended(sectionMap.get(7) as Buffer, exports));
  sectionMap.set(10, Buffer.concat([u(n + added.length), ...bodies, ...added]));
  const out = cat(
    header,
    ...Array.from(sectionMap, ([id, data]) => cat([id], sized(data))),
  );
  const mod = new WebAssembly.Module(out as any);
  assert.deepEqual(WebAssembly.Module.imports(mod), imports);
  const all = WebAssembly.Module.exports(mod);
  assert.deepEqual(all.slice(0, -exports.length), WebAssembly.Module.exports(original));
  assert.equal(all.filter((item) => item.name.startsWith("fc_")).length, exports.length);
  return out;
}

export function profileEditor(input: Buffer): Buffer {
  return instrument(input, editorSourceHash, editorTargets);
}

export function profileGame(input: Buffer): Buffer {
  return instrument(input, gameSourceHash, gameTargets, true, true);
}
