import assert from "node:assert/strict";
import { createHash } from "node:crypto";

export function hash(data: Buffer): string {
  return createHash("sha256").update(data).digest("hex");
}

export function cat(...pieces: Array<Buffer | number[]>): Buffer {
  return Buffer.concat(pieces.map((piece) => Buffer.from(piece)));
}

/** Unsigned LEB128. */
export function u(n: number): Buffer {
  const bytes: number[] = [];
  do {
    const low = n & 127;
    n >>>= 7;
    bytes.push(low | (n ? 128 : 0));
  } while (n);
  return Buffer.from(bytes);
}

/** Length-prefixed vector/block payload. */
export function sized(value: Buffer): Buffer {
  return cat(u(value.length), value);
}

export interface Reader {
  take(length: number): Buffer;
  num(): number;
  block(): Buffer;
  remaining(): number;
}

export function reader(data: Buffer): Reader {
  let position = 0;
  function take(length: number): Buffer {
    assert(position + length <= data.length);
    const out = data.subarray(position, position + length);
    position += length;
    return out;
  }
  function num(): number {
    let value = 0;
    for (let i = 0; i < 5; i++) {
      const byte = take(1)[0] as number;
      value += (byte & 127) * 2 ** (7 * i);
      if (!(byte & 128)) return value;
    }
    throw new Error("invalid index");
  }
  return { take, num, block: () => take(num()), remaining: () => data.length - position };
}

/** Extend a vector section (count + payload) with extra encoded entries. */
export function extended(section: Buffer, extra: Buffer[]): Buffer {
  const sectionReader = reader(section);
  const count = sectionReader.num();
  return cat(
    u(count + extra.length),
    sectionReader.take(sectionReader.remaining()),
    ...extra,
  );
}

/** Read every wasm section, preserving order; rejects duplicate ids. */
export function sections(data: Buffer): { header: Buffer; sections: Map<number, Buffer> } {
  const input = reader(data);
  const header = input.take(8);
  const out = new Map<number, Buffer>();
  while (input.remaining()) {
    const id = input.take(1)[0] as number;
    assert(!out.has(id));
    out.set(id, input.block());
  }
  return { header, sections: out };
}
