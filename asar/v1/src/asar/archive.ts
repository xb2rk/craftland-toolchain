import { createHash } from "node:crypto";

/** ASAR integrity block size used by Electron and the proven builder. */
export const ASAR_BLOCK_SIZE = 4 * 1024 * 1024;

/** Size of the little-endian preamble before the header JSON. */
export const ASAR_PREAMBLE_SIZE = 16;

export type JsonObject = Record<string, unknown>;

export interface AsarLeaf extends JsonObject {
  offset: string | number;
  size: string | number;
  integrity?: AsarIntegrity;
}

export interface AsarIntegrity {
  algorithm: "SHA256";
  hash: string;
  blockSize: number;
  blocks: string[];
}

export interface ParsedAsar {
  /** Header object in original key order (JSON.parse preserves string-key order). */
  header: JsonObject;
  /** Leaf path -> header leaf node. */
  leaves: Map<string, AsarLeaf>;
  /** Leaf layout order, sorted stably by stock offset. */
  order: string[];
  /** Absolute offset of the first leaf payload. */
  dataBase: number;
  /** Header JSON length from the preamble. */
  headerSize: number;
}

export class AsarFormatError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "AsarFormatError";
  }
}

export function align4(n: number): number {
  return (n + 3) & ~3;
}

function isRecord(value: unknown): value is JsonObject {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function leafInt(node: AsarLeaf, key: "offset" | "size"): number {
  const raw = node[key];
  if (typeof raw === "string") {
    const value = Number.parseInt(raw, 10);
    if (!Number.isSafeInteger(value)) {
      throw new AsarFormatError(`leaf field ${key} is not an integer: ${raw}`);
    }
    return value;
  }
  if (typeof raw === "number" && Number.isSafeInteger(raw)) {
    return raw;
  }
  throw new AsarFormatError(`leaf field ${key} has unsupported type ${typeof raw}`);
}

export function leafOffsetSize(node: AsarLeaf): { offset: number; size: number } {
  return { offset: leafInt(node, "offset"), size: leafInt(node, "size") };
}

function walkLeaves(
  files: unknown,
  prefix: string,
  leaves: Map<string, AsarLeaf>,
  order: string[] | undefined,
): void {
  if (!isRecord(files)) {
    return;
  }
  for (const key of Object.keys(files)) {
    const child = files[key];
    if (!isRecord(child)) {
      continue;
    }
    const path = prefix === "" ? key : `${prefix}/${key}`;
    if (Object.prototype.hasOwnProperty.call(child, "files")) {
      walkLeaves(child.files, path, leaves, order);
      continue;
    }
    if (
      !Object.prototype.hasOwnProperty.call(child, "offset") ||
      !Object.prototype.hasOwnProperty.call(child, "size")
    ) {
      throw new AsarFormatError(`leaf ${path} has no offset/size`);
    }
    leaves.set(path, child as AsarLeaf);
    order?.push(path);
  }
}

/**
 * Parse one ASAR archive. The parser is deliberately strict about the
 * layout: leaves must be contiguous and inside the payload area, which
 * catches truncated or corrupt inputs before a builder writes anything.
 */
export function parseAsar(data: Buffer): ParsedAsar {
  if (data.length < ASAR_PREAMBLE_SIZE) {
    throw new AsarFormatError(`asar too small: ${data.length} byte(s), need at least 16`);
  }
  const headerSize = data.readUInt32LE(12);
  const headerEnd = ASAR_PREAMBLE_SIZE + headerSize;
  if (headerEnd > data.length) {
    throw new AsarFormatError(
      `truncated asar header: header JSON ends at ${headerEnd}, file is ${data.length} bytes`,
    );
  }
  let header: unknown;
  try {
    header = JSON.parse(data.subarray(ASAR_PREAMBLE_SIZE, headerEnd).toString("utf8"));
  } catch (err) {
    throw new AsarFormatError(`asar header JSON: ${(err as Error).message}`);
  }
  if (!isRecord(header)) {
    throw new AsarFormatError("asar header top level must be a JSON object");
  }
  const leaves = new Map<string, AsarLeaf>();
  const order: string[] = [];
  walkLeaves(header.files, "", leaves, order);

  order.sort((a, b) => {
    const left = leafOffsetSize(leaves.get(a) as AsarLeaf).offset;
    const right = leafOffsetSize(leaves.get(b) as AsarLeaf).offset;
    return left - right;
  });

  for (let i = 0; i + 1 < order.length; i++) {
    const current = leaves.get(order[i]) as AsarLeaf;
    const next = leaves.get(order[i + 1]) as AsarLeaf;
    const currentRange = leafOffsetSize(current);
    const nextRange = leafOffsetSize(next);
    if (currentRange.offset + currentRange.size !== nextRange.offset) {
      throw new AsarFormatError(`non-contiguous layout at ${order[i]}`);
    }
  }

  const dataBase = ASAR_PREAMBLE_SIZE + align4(headerSize);
  const limit = data.length - dataBase;
  for (const path of order) {
    const node = leaves.get(path) as AsarLeaf;
    const range = leafOffsetSize(node);
    if (range.offset < 0 || range.size < 0 || range.offset + range.size > limit) {
      throw new AsarFormatError(
        `leaf ${path} range [${range.offset},${range.offset + range.size}) exceeds file data (${limit} bytes)`,
      );
    }
  }
  return { header, leaves, order, dataBase, headerSize };
}

/** Slice every leaf payload out of a parsed archive. */
export function extractBlobs(parsed: ParsedAsar, data: Buffer): Map<string, Buffer> {
  const blobs = new Map<string, Buffer>();
  for (const [path, node] of parsed.leaves) {
    const range = leafOffsetSize(node);
    const start = parsed.dataBase + range.offset;
    const end = start + range.size;
    if (start < 0 || end > data.length) {
      throw new AsarFormatError(
        `leaf ${path} range [${start},${end}) out of bounds (file ${data.length} bytes)`,
      );
    }
    blobs.set(path, data.subarray(start, end));
  }
  return blobs;
}

/** Extract one leaf by path. */
export function extractLeaf(parsed: ParsedAsar, data: Buffer, path: string): Buffer {
  const node = parsed.leaves.get(path);
  if (!node) {
    throw new AsarFormatError(`leaf not found: ${path}`);
  }
  const range = leafOffsetSize(node);
  const start = parsed.dataBase + range.offset;
  const end = start + range.size;
  if (start < 0 || end > data.length) {
    throw new AsarFormatError(`leaf ${path} is outside file data`);
  }
  return data.subarray(start, end);
}

/** Build the integrity object for one replaced leaf. */
export function integrityFor(data: Buffer): AsarIntegrity {
  const blocks: string[] = [];
  if (data.length === 0) {
    blocks.push(createHash("sha256").update(Buffer.alloc(0)).digest("hex"));
  } else {
    for (let offset = 0; offset < data.length; offset += ASAR_BLOCK_SIZE) {
      const end = Math.min(offset + ASAR_BLOCK_SIZE, data.length);
      blocks.push(createHash("sha256").update(data.subarray(offset, end)).digest("hex"));
    }
  }
  return {
    algorithm: "SHA256",
    hash: createHash("sha256").update(data).digest("hex"),
    blockSize: ASAR_BLOCK_SIZE,
    blocks,
  };
}

function cloneJson(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map(cloneJson);
  }
  if (isRecord(value)) {
    const out: JsonObject = {};
    for (const key of Object.keys(value)) {
      out[key] = cloneJson(value[key]);
    }
    return out;
  }
  return value;
}

/**
 * Serialize a parsed archive, optionally replacing leaf payloads.
 *
 * The header is cloned and re-emitted in its original key order with
 * compact JSON separators. Integrity is written only for replaced
 * leaves, matching the proven builder. Passing no replacements is the
 * byte-identical self-test used before any patch is applied.
 */
export function buildAsar(
  parsed: ParsedAsar,
  blobs: Map<string, Buffer>,
  replacements: Map<string, Buffer> = new Map(),
): Buffer {
  const header = cloneJson(parsed.header) as JsonObject;
  const nodes = new Map<string, AsarLeaf>();
  walkLeaves(header.files, "", nodes, undefined);

  for (const path of replacements.keys()) {
    if (!nodes.has(path)) {
      throw new AsarFormatError(`replacement target is not a header leaf: ${path}`);
    }
  }

  const parts: Buffer[] = [];
  let offset = 0;
  for (const path of parsed.order) {
    const replacement = replacements.get(path);
    const data = replacement ?? blobs.get(path);
    if (!data) {
      throw new AsarFormatError(`no blob for leaf ${path}`);
    }
    const node = nodes.get(path);
    if (!node) {
      throw new AsarFormatError(`leaf ${path} not in header`);
    }
    node.size = data.length;
    node.offset = String(offset);
    if (replacement) {
      node.integrity = integrityFor(data);
    }
    parts.push(data);
    offset += data.length;
  }

  const json = Buffer.from(JSON.stringify(header), "utf8");
  const aligned = align4(json.length);
  const preamble = Buffer.alloc(ASAR_PREAMBLE_SIZE);
  preamble.writeUInt32LE(4, 0);
  preamble.writeUInt32LE(8 + aligned, 4);
  preamble.writeUInt32LE(aligned + 4, 8);
  preamble.writeUInt32LE(json.length, 12);
  const padding = Buffer.alloc(aligned - json.length);
  return Buffer.concat([preamble, json, padding, ...parts]);
}

/** Repack without changes and report whether the archive is byte-identical. */
export function verifyUnchanged(data: Buffer): boolean {
  const parsed = parseAsar(data);
  const blobs = extractBlobs(parsed, data);
  return buildAsar(parsed, blobs).equals(data);
}
