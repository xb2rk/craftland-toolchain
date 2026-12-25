import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";

import { extractBlobs, parseAsar } from "../asar/archive";
import { chunkMap, resolveSpecPath } from "../specs/chunk";
import { loadSpecFile } from "../specs/load";
import { INFO_CATALOG } from "./anchors";

export interface VerifyAnchorsOptions {
  stockPath: string;
  specPath: string;
  out?: (line: string) => void;
}

export interface VerifyAnchorsResult {
  ok: boolean;
  failures: number;
  leaves: number;
  jsLeaves: number;
}

/** Count non-overlapping occurrences of `needle` in `haystack`. */
export function countOccurrences(haystack: Buffer, needle: string): number {
  if (needle === "") {
    return 0;
  }
  const target = Buffer.from(needle, "utf8");
  let count = 0;
  let at = 0;
  for (;;) {
    const found = haystack.indexOf(target, at);
    if (found < 0) {
      break;
    }
    count++;
    at = found + target.length;
  }
  return count;
}

function hitsStr(hits: ReadonlyArray<readonly [string, number]>): string {
  return `[${hits.map(([path, count]) => `(${JSON.stringify(path)}, ${count})`).join(", ")}]`;
}

function previewFind(find: string, limit = 110): string {
  const chars = Array.from(find);
  return chars.length > limit ? chars.slice(0, limit).join("") : find;
}

/**
 * Assert every loader spec `find` occurs exactly `count` times in its
 * target leaf and exactly `count` times globally across window JS
 * leaves (excluding node_modules).
 */
export function verifyAnchors(options: VerifyAnchorsOptions): VerifyAnchorsResult {
  const out = options.out ?? (() => {});
  if (!existsSync(options.stockPath)) {
    throw new Error(`stock asar not found: ${options.stockPath}`);
  }
  if (!existsSync(options.specPath)) {
    throw new Error(`spec not found: ${options.specPath}`);
  }
  const spec = loadSpecFile(options.specPath);
  const raw = readFileSync(options.stockPath);
  const parsed = parseAsar(raw);
  const blobs = extractBlobs(parsed, raw);
  const jsLeaves = [...parsed.leaves.keys()]
    .filter((path) => path.endsWith(".js") && !path.includes("node_modules/"))
    .sort();

  out(`stock: ${options.stockPath}`);
  out(`stock size: ${raw.length} bytes  sha256: ${createHash("sha256").update(raw).digest("hex")}`);
  out(`leaves: ${parsed.leaves.size} total, ${jsLeaves.length} window .js (excl. node_modules)`);
  out(`spec: ${options.specPath} (id=${spec.id})\n`);

  const chunks = chunkMap(blobs);
  let failures = 0;
  for (const entry of spec.files) {
    let path: string;
    try {
      path = resolveSpecPath(entry.path, blobs, chunks);
    } catch (err) {
      out(`FAIL target leaf missing in stock: ${entry.path} (${(err as Error).message})`);
      failures++;
      continue;
    }
    const blob = blobs.get(path);
    if (!blob) {
      out(`FAIL target leaf missing in stock: ${path}`);
      failures++;
      continue;
    }
    for (const rule of entry.replacements ?? []) {
      const expected = rule.count ?? 1;
      const targetCount = countOccurrences(blob, rule.find);
      const hits: Array<[string, number]> = [];
      let global = 0;
      for (const leaf of jsLeaves) {
        const count = countOccurrences(blobs.get(leaf) as Buffer, rule.find);
        if (count > 0) {
          hits.push([leaf, count]);
          global += count;
        }
      }
      const ok = targetCount === expected && global === expected;
      if (!ok) {
        failures++;
      }
      out(
        `${ok ? "OK  " : "FAIL"} ${path}  target_count=${targetCount} expected=${expected} global_js_count=${global} hits=${hitsStr(hits)}`,
      );
      out(`     find: ${JSON.stringify(previewFind(rule.find))}`);
    }
  }

  out("\nINFO catalog (design-doc anchors not in loader spec; non-fatal):");
  for (const [label, anchor] of INFO_CATALOG) {
    const hits: Array<[string, number]> = [];
    let global = 0;
    for (const leaf of jsLeaves) {
      const count = countOccurrences(blobs.get(leaf) as Buffer, anchor);
      if (count > 0) {
        hits.push([leaf, count]);
        global += count;
      }
    }
    out(`  INFO ${label.padEnd(28)} global_js_count=${global} hits=${hitsStr(hits)}`);
  }
  out("");
  return { ok: failures === 0, failures, leaves: parsed.leaves.size, jsLeaves: jsLeaves.length };
}
