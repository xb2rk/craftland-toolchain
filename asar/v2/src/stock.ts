import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";

import { buildAsar, extractBlobs, parseAsar, verifyUnchanged, type ParsedAsar } from "./asar";

export interface StockIndex {
  path: string;
  buffer: Buffer;
  parsed: ParsedAsar;
  blobs: ReadonlyMap<string, Buffer>;
  chunkMap: ReadonlyMap<string, string>;
  entryMap: ReadonlyMap<string, string>;
  baselineId: string;
  stockSha256: string;
  version: string;
  leaves: number;
}

const CHUNK_RUNTIME_RE =
  /\.u=e=>"js\/"\+\((\{[^{}]*\})\[[^\]]*\]\|\|e\)\+"\."\+\{([^{}]*)\}\[[^\]]*\]\+"\.js"/g;
const CHUNK_PAIR_RE = /(\d+):"([^"]*)"/g;
const ENTRY_SCRIPT_RE = /<script[^>]*\bsrc="(?:app:\/\/\.\/|\/)js\/([^"/]+)\.([0-9a-f]{8})\.js"/g;

export function computeChunkMap(blobs: ReadonlyMap<string, Buffer>): Map<string, string> {
  const names = new Map<string, string>();
  const hashes = new Map<string, string>();
  for (const key of [...blobs.keys()].filter((k) => k.endsWith(".js")).sort()) {
    const text = blobs.get(key)?.toString("utf8") ?? "";
    for (const match of text.matchAll(CHUNK_RUNTIME_RE)) {
      for (const [raw, store] of [
        [match[1] ?? "", names],
        [match[2] ?? "", hashes],
      ] as const) {
        for (const pair of raw.matchAll(CHUNK_PAIR_RE)) {
          const id = pair[1]!;
          const value = pair[2]!;
          const old = store.get(id);
          if (old !== undefined && old !== value) {
            throw new Error(
              `conflicting webpack chunk mapping for id ${id} (${JSON.stringify(old)} vs ${JSON.stringify(value)} in ${key})`,
            );
          }
          store.set(id, value);
        }
      }
    }
  }
  const out = new Map<string, string>();
  for (const [id, hash] of hashes) {
    out.set(id, `js/${names.get(id) || id}.${hash}.js`);
  }
  return out;
}

export function computeEntryMap(blobs: ReadonlyMap<string, Buffer>): Map<string, string> {
  // Collect every (stem -> leaf) candidate with provenance. A stem resolves
  // fail-closed: the candidate from its own HTML file wins; otherwise all
  // HTML files must agree on one leaf. Ambiguity is an error, never a guess.
  const candidates = new Map<string, Array<{ leaf: string; fromOwnHtml: boolean; html: string }>>();
  for (const key of [...blobs.keys()].filter((k) => k.endsWith(".html")).sort()) {
    const text = blobs.get(key)?.toString("utf8") ?? "";
    const stemFromFile = key
      .split("/")
      .pop()!
      .replace(/\.html$/, "");
    for (const match of text.matchAll(ENTRY_SCRIPT_RE)) {
      const stem = match[1]!;
      const leaf = `js/${stem}.${match[2]!}.js`;
      if (!blobs.has(leaf)) continue;
      const list = candidates.get(stem) ?? [];
      list.push({ leaf, fromOwnHtml: stem === stemFromFile, html: key });
      candidates.set(stem, list);
    }
  }
  const out = new Map<string, string>();
  for (const [stem, list] of [...candidates.entries()].sort()) {
    const own = list.filter((c) => c.fromOwnHtml);
    const distinct = new Set(list.map((c) => c.leaf));
    if (own.length > 0) {
      const ownLeaves = new Set(own.map((c) => c.leaf));
      if (ownLeaves.size !== 1) {
        throw new Error(
          `ambiguous entry "${stem}": own HTML references ${[...ownLeaves].join(", ")}`,
        );
      }
      out.set(stem, [...ownLeaves][0]!);
      continue;
    }
    if (distinct.size !== 1) {
      throw new Error(
        `ambiguous entry "${stem}": referenced as ${[...distinct].join(", ")} by ${list.map((c) => c.html).join(", ")}`,
      );
    }
    out.set(stem, [...distinct][0]!);
  }
  return out;
}

export function baselineIdOf(blobs: ReadonlyMap<string, Buffer>): string {
  const hash = createHash("sha256");
  for (const key of [...blobs.keys()].sort()) {
    const digest = createHash("sha256").update(blobs.get(key)!).digest("hex");
    hash.update(`${key}\0${digest}\n`);
  }
  return hash.digest("hex").slice(0, 16);
}

export function openStock(path: string): StockIndex {
  const buffer = readFileSync(path);
  const parsed = parseAsar(buffer);
  const blobs = extractBlobs(parsed, buffer);
  if (!verifyUnchanged(buffer)) {
    throw new Error(`repacker does not reproduce stock byte-for-byte: ${path}`);
  }
  const chunkMap = computeChunkMap(blobs);
  const entryMap = computeEntryMap(blobs);
  let version = "";
  const pkg = blobs.get("package.json");
  if (pkg) {
    try {
      const parsedPkg = JSON.parse(pkg.toString("utf8")) as { version?: string };
      version = parsedPkg.version ?? "";
    } catch {
      version = "";
    }
  }
  return {
    path,
    buffer,
    parsed,
    blobs,
    chunkMap,
    entryMap,
    baselineId: baselineIdOf(blobs),
    stockSha256: createHash("sha256").update(buffer).digest("hex"),
    version,
    leaves: parsed.leaves.size,
  };
}

export function buildCandidate(index: StockIndex, replacements: Map<string, Buffer>): Buffer {
  const blobs = new Map(index.blobs);
  return buildAsar(index.parsed, blobs, replacements);
}
