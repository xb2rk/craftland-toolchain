import assert from "node:assert/strict";

export interface HudCallRow {
  id: number;
  length: number;
  calls: Array<[number | "indirect", number, string]>;
}

/**
 * Decode direct calls only. Refuses unfamiliar opcodes instead of
 * scanning raw bytes. Port of the old `inspect_hud_wasm.js` probe.
 */
export function inspectHud(
  data: Buffer,
  names: ReadonlyArray<string> | Readonly<Record<string, string>>,
  selected: ReadonlySet<number>,
): HudCallRow[] {
  const nameOf = (id: number | "indirect"): string =>
    typeof id === "number" ? ((names as Record<string, string>)[String(id)] ?? "") : "";
  let i = 8;
  function num(): number {
    let n = 0;
    let k = 1;
    for (let j = 0; j < 10; j++) {
      if (i >= data.length) throw new Error("truncated");
      const b = data[i++] as number;
      n += (b & 127) * k;
      if (b < 128) return n;
      k *= 128;
    }
    throw new Error("bad LEB");
  }
  function calls(end: number): Array<[number | "indirect", number]> {
    const counts = new Map<number | "indirect", number>();
    for (let j = num(); j > 0; j--) {
      num();
      i++;
    }
    while (i < end) {
      const op = data[i++] as number;
      if (op === 16) {
        const to = num();
        counts.set(to, (counts.get(to) ?? 0) + 1);
      } else if (op === 17) {
        num();
        num();
        counts.set("indirect", (counts.get("indirect") ?? 0) + 1);
      } else if (op === 14) {
        for (let n = num(); n >= 0; n--) num();
      } else if (op >= 40 && op <= 62) {
        num();
        num();
      } else if (
        [2, 3, 4, 12, 13, 63, 64, 65, 66].includes(op) ||
        (op >= 32 && op <= 36)
      ) {
        num();
      } else if (op === 67) {
        i += 4;
      } else if (op === 68) {
        i += 8;
      } else if ([0, 1, 5, 11, 15, 26, 27].includes(op) || (op >= 69 && op <= 196)) {
        continue;
      } else {
        throw new Error(`unsupported opcode ${op}`);
      }
    }
    assert.equal(i, end);
    return [...counts].map(([id, n]) => [id, n]);
  }
  const base = WebAssembly.Module.imports(new WebAssembly.Module(data as any)).length;
  const rows: HudCallRow[] = [];
  while (i < data.length) {
    const kind = data[i++] as number;
    const size = num();
    const end = i + size;
    if (kind === 10) {
      const n = num();
      for (let id = base; id < base + n; id++) {
        const length = num();
        const next = i + length;
        if (selected.has(id)) {
          rows.push({
            id,
            length,
            calls: calls(next).map(([to, count]) => [
              to,
              count,
              nameOf(to).split("_m")[0],
            ]),
          });
        }
        i = next;
      }
    }
    i = end;
  }
  return rows;
}
