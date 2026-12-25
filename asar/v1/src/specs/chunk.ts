import { SpecError } from "./types";

const CHUNK_RUNTIME_RE =
  /\.u=e=>"js\/"\+\((\{[^{}]*\})\[[^\]]*\]\|\|e\)\+"\."\+\{([^{}]*)\}\[[^\]]*\]\+"\.js"/g;
const CHUNK_PAIR_RE = /(\d+):"([^"]*)"/g;

/**
 * Merge webpack runtime chunk maps embedded in JS leaves into
 * chunk id -> stock leaf path. Conflicting maps are an error, never a
 * guess. Reading the stock blobs keeps `chunk:<id>` specs valid across
 * Studio updates that only rehash file names.
 */
export function chunkMap(blobs: ReadonlyMap<string, Buffer>): Map<string, string> {
  const names = new Map<string, string>();
  const hashes = new Map<string, string>();
  const keys = [...blobs.keys()].filter((key) => key.endsWith(".js")).sort();
  for (const key of keys) {
    const text = blobs.get(key)?.toString("utf8") ?? "";
    for (const match of text.matchAll(CHUNK_RUNTIME_RE)) {
      const namesRaw = match[1] ?? "";
      const hashesRaw = match[2] ?? "";
      for (const pair of namesRaw.matchAll(CHUNK_PAIR_RE)) {
        const id = pair[1] ?? "";
        const value = pair[2] ?? "";
        const old = names.get(id);
        if (old !== undefined && old !== value) {
          throw new SpecError(
            `conflicting webpack chunk mapping for id ${id} (${JSON.stringify(old)} vs ${JSON.stringify(value)} in ${key})`,
          );
        }
        names.set(id, value);
      }
      for (const pair of hashesRaw.matchAll(CHUNK_PAIR_RE)) {
        const id = pair[1] ?? "";
        const value = pair[2] ?? "";
        const old = hashes.get(id);
        if (old !== undefined && old !== value) {
          throw new SpecError(
            `conflicting webpack chunk mapping for id ${id} (${JSON.stringify(old)} vs ${JSON.stringify(value)} in ${key})`,
          );
        }
        hashes.set(id, value);
      }
    }
  }
  const out = new Map<string, string>();
  for (const [id, hash] of hashes) {
    const name = names.get(id) || id;
    out.set(id, `js/${name}.${hash}.js`);
  }
  return out;
}

/**
 * Resolve a spec path:
 *  - `chunk:<id>`: webpack runtime map composition;
 *  - `name:<prefix>`: unique `js/<prefix>.<hash>.js` entry leaf;
 *  - anything else: literal stock leaf path.
 */
export function resolveSpecPath(
  path: string,
  blobs: ReadonlyMap<string, Buffer>,
  chunks: ReadonlyMap<string, string>,
): string {
  if (path.startsWith("chunk:")) {
    const id = path.slice("chunk:".length);
    const resolved = chunks.get(id);
    if (!resolved) {
      throw new SpecError(`unknown chunk id ${JSON.stringify(id)} (not in webpack runtime map)`);
    }
    return resolved;
  }
  if (path.startsWith("name:")) {
    const prefix = `js/${path.slice("name:".length)}.`;
    const matches = [...blobs.keys()]
      .filter((key) => key.startsWith(prefix) && key.endsWith(".js"))
      .sort();
    if (matches.length !== 1) {
      throw new SpecError(
        `name: path ${JSON.stringify(path)} resolves to ${matches.length} leaves [${matches.join(", ")}], want exactly 1`,
      );
    }
    return matches[0] as string;
  }
  return path;
}
