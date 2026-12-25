import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { findSha256 } from "./anchor";
import { resolveSpecPath } from "./chunk";
import { chunkAddressOf, nameAddressOf } from "./signatures";
import { Spec, SpecError } from "./types";

export const DEFAULT_MIN_LIT_LEN = 8;
export const DEFAULT_DUP_MAX_CHUNKS = 6;

export interface DupCandidate {
  chunk: string;
  matchedLiterals: string[];
  exact: boolean;
  coveredBy: string[];
  evidence: string;
}

export interface DupResult {
  specId: string;
  path: string;
  resolvedPath: string;
  index: number;
  find: string;
  expectedCount: number;
  rawLiterals: string[];
  distinctiveLiterals: string[];
  genericLiterals: string[];
  targetLiteralCounts: Map<string, number>;
  disposition: string;
  reason: string;
  candidates: DupCandidate[];
}

export interface ReplaceFileRecord {
  specId: string;
  path: string;
}

export interface DupAllowEntry {
  specId: string;
  path: string;
  findSha256: string;
  candidateChunk: string;
  reason: string;
}

export interface DupUnallowedWarning {
  specId: string;
  path: string;
  resolvedPath: string;
  index: number;
  candidateLeaf: string;
  candidateAddress: string;
  matchedLiterals: string[];
  exact: boolean;
}

/** Whether a leaf is an application window chunk (`.js` outside node_modules/). */
export function isWindowJS(path: string): boolean {
  return path.endsWith(".js") && !path.startsWith("node_modules/");
}

/** Extract quoted string literals of at least `minLen` code points from JS. */
export function extractStringLiterals(find: string, minLen: number): string[] {
  const chars = Array.from(find);
  const n = chars.length;
  const out: string[] = [];
  const seen = new Set<string>();
  let i = 0;
  while (i < n) {
    const c = chars[i]!;
    if (c === "'" || c === '"' || c === "`") {
      const quote = c;
      let j = i + 1;
      const buf: string[] = [];
      while (j < n) {
        const ch = chars[j]!;
        if (ch === "\\" && j + 1 < n) {
          buf.push(chars[j]!, chars[j + 1]!);
          j += 2;
          continue;
        }
        if (ch === quote) {
          break;
        }
        buf.push(ch);
        j++;
      }
      const inner = buf.join("");
      const parts = quote === "`" ? inner.split(/\$\{[^}]*\}/g) : [inner];
      for (const part of parts) {
        if (Array.from(part).length >= minLen && !seen.has(part)) {
          seen.add(part);
          out.push(part);
        }
      }
      i = j + 1;
    } else {
      i++;
    }
  }
  return out;
}

/** Whitespace-collapsed context snippet around the first hit of `needle`. */
export function contextSnippet(
  text: string,
  needle: string,
  before: number,
  after: number,
  limit: number,
): string {
  const textRunes = Array.from(text);
  const needleRunes = Array.from(needle);
  const idx = indexRunes(textRunes, needleRunes);
  if (idx < 0) {
    const short = needleRunes.length > 40 ? needleRunes.slice(0, 40).join("") : needle;
    return `offset=-1 (needle ${JSON.stringify(short)} not found)`;
  }
  const lo = Math.max(0, idx - before);
  const hi = Math.min(textRunes.length, idx + needleRunes.length + after);
  let snippet = textRunes.slice(lo, hi).join("").replace(/\s+/g, " ").trim();
  const runes = Array.from(snippet);
  if (runes.length > limit) {
    snippet = `${runes.slice(0, limit).join("")}...`;
  }
  return `offset=${idx} context=...${snippet}...`;
}

function indexRunes(haystack: readonly string[], needle: readonly string[]): number {
  if (needle.length === 0) {
    return 0;
  }
  outer: for (let i = 0; i + needle.length <= haystack.length; i++) {
    for (let j = 0; j < needle.length; j++) {
      if (haystack[i + j] !== needle[j]) {
        continue outer;
      }
    }
    return i;
  }
  return -1;
}

function countOccurrences(text: string, needle: string): number {
  if (needle === "") {
    return Array.from(text).length + 1;
  }
  let count = 0;
  let at = 0;
  for (;;) {
    const found = text.indexOf(needle, at);
    if (found < 0) {
      break;
    }
    count++;
    at = found + needle.length;
  }
  return count;
}

interface TargetRef {
  key: string;
  path: string;
  specId: string;
  index: number;
  label: string;
}

/** Scan stock window texts for semantic-duplicate candidates. */
export function scanDuplicates(
  selected: readonly Spec[],
  windowTexts: ReadonlyMap<string, string>,
  minLen: number,
  maxChunks: number,
  resolve?: (path: string) => string,
): { results: DupResult[]; replaceFileRecords: ReplaceFileRecord[] } {
  const resolvePath = resolve ?? ((p: string) => p);
  const records: DupResult[] = [];
  const replaceFileRecords: ReplaceFileRecord[] = [];
  for (const spec of selected) {
    for (const entry of spec.files) {
      if (entry.replace_file) {
        replaceFileRecords.push({ specId: spec.id, path: entry.path });
        continue;
      }
      (entry.replacements ?? []).forEach((rule, index) => {
        records.push({
          specId: spec.id,
          path: entry.path,
          resolvedPath: resolvePath(entry.path),
          index,
          find: rule.find,
          expectedCount: rule.count ?? 1,
          rawLiterals: extractStringLiterals(rule.find, minLen),
          distinctiveLiterals: [],
          genericLiterals: [],
          targetLiteralCounts: new Map(),
          disposition: "",
          reason: "",
          candidates: [],
        });
      });
    }
  }

  // literal -> set of window chunks containing it (presence only).
  const distinctLiterals = new Set<string>();
  for (const record of records) {
    for (const lit of record.rawLiterals) {
      distinctLiterals.add(lit);
    }
  }
  const litChunks = new Map<string, Set<string>>();
  const chunkNames = [...windowTexts.keys()].sort();
  for (const lit of distinctLiterals) {
    const hits = new Set<string>();
    for (const chunk of chunkNames) {
      if (lit === "" || (windowTexts.get(chunk) as string).includes(lit)) {
        hits.add(chunk);
      }
    }
    litChunks.set(lit, hits);
  }

  for (const record of records) {
    for (const lit of record.rawLiterals) {
      const n = litChunks.get(lit)?.size ?? 0;
      if (n > 0 && n <= maxChunks) {
        record.distinctiveLiterals.push(lit);
      }
      if (n > maxChunks) {
        record.genericLiterals.push(lit);
      }
    }
  }

  const litTargets = new Map<string, TargetRef[]>();
  const exactTargets = new Map<string, TargetRef[]>();
  const selfRefs = new Map<DupResult, TargetRef>();
  for (const record of records) {
    const key = `${record.specId}#${record.index}@${record.resolvedPath}`;
    const ref: TargetRef = {
      key,
      path: record.resolvedPath,
      specId: record.specId,
      index: record.index,
      label: `${record.specId}#${record.index}`,
    };
    selfRefs.set(record, ref);
    for (const lit of record.distinctiveLiterals) {
      const list = litTargets.get(lit) ?? [];
      list.push(ref);
      litTargets.set(lit, list);
    }
    const exact = exactTargets.get(record.find) ?? [];
    exact.push(ref);
    exactTargets.set(record.find, exact);
  }

  for (const record of records) {
    const self = selfRefs.get(record)!;
    const target = record.resolvedPath;
    const candidates: DupCandidate[] = [];
    for (const chunk of chunkNames) {
      if (chunk === target) {
        continue;
      }
      const text = windowTexts.get(chunk) as string;
      const matched = record.distinctiveLiterals.filter((lit) => litChunks.get(lit)?.has(chunk));
      const exact = record.find !== "" && text.includes(record.find);
      const isCandidate =
        exact ||
        (matched.length > 0 && (record.distinctiveLiterals.length <= 1 || matched.length >= 2));
      if (!isCandidate) {
        continue;
      }
      const coveredSet = new Set<string>();
      for (const lit of matched) {
        for (const ref of litTargets.get(lit) ?? []) {
          if (ref.path === chunk && ref.key !== self.key) {
            coveredSet.add(ref.label);
          }
        }
      }
      if (exact) {
        for (const ref of exactTargets.get(record.find) ?? []) {
          if (ref.path === chunk && ref.key !== self.key) {
            coveredSet.add(`${ref.label} (exact)`);
          }
        }
      }
      const coveredBy = [...coveredSet].sort();
      let needle = record.find;
      if (matched.length > 0) {
        needle = matched[0] as string;
      } else {
        const runes = Array.from(needle);
        if (runes.length > 60) {
          needle = runes.slice(0, 60).join("");
        }
      }
      candidates.push({
        chunk,
        matchedLiterals: matched,
        exact,
        coveredBy,
        evidence: contextSnippet(text, needle, 60, 60, 180),
      });
    }
    const uncovered = candidates.some((candidate) => candidate.coveredBy.length === 0);
    if (uncovered) {
      record.disposition = "duplicate-found-unpatched";
      record.reason = "uncovered candidate chunk(s)";
    } else if (candidates.length > 0) {
      record.disposition = "patched-target";
      record.reason = "every candidate chunk covered by a sharing replacement";
    } else {
      record.disposition = "unique";
      if (record.rawLiterals.length === 0) {
        record.reason = "no quoted literals >= min length in find (no signal)";
      } else if (record.distinctiveLiterals.length === 0) {
        record.reason = "only generic literals (in > max_chunks chunks)";
      } else {
        record.reason = "distinctive literals only in target chunk";
      }
    }
    const targetText = windowTexts.get(target) ?? "";
    record.targetLiteralCounts = new Map();
    for (const lit of record.rawLiterals) {
      record.targetLiteralCounts.set(lit, countOccurrences(targetText, lit));
    }
    record.candidates = candidates;
  }
  return { results: records, replaceFileRecords };
}

function quoteList(items: readonly string[]): string {
  return `[${items.map((item) => JSON.stringify(item)).join(", ")}]`;
}

/** Print the full duplicate scan report; returns unpatched record count. */
export function printDuplicateReport(
  out: (line: string) => void,
  results: readonly DupResult[],
  replaceFileRecords: readonly ReplaceFileRecord[],
  nWindow: number,
  minLen: number,
  maxChunks: number,
): number {
  const counts = new Map<string, number>();
  let unpatched = 0;
  for (const r of results) {
    counts.set(r.disposition, (counts.get(r.disposition) ?? 0) + 1);
    if (r.disposition === "duplicate-found-unpatched") {
      unpatched++;
    }
  }
  out(
    `duplicate scan: ${results.length} replacement(s) over ${nWindow} window JS leaves (min-lit-len=${minLen}, distinctive=literal in <=${maxChunks} chunks)`,
  );
  out(
    "  dispositions: unique = literals/exact anchor only in target chunk; patched-target = also in other chunk(s) but every one is patched by a sharing replacement; duplicate-found-unpatched = WARN, uncovered candidate(s)",
  );
  out(
    `  summary: unique=${counts.get("unique") ?? 0} patched-target=${counts.get("patched-target") ?? 0} duplicate-found-unpatched=${counts.get("duplicate-found-unpatched") ?? 0} replace_file-skipped=${replaceFileRecords.length}`,
  );
  for (const r of results) {
    if (r.disposition !== "duplicate-found-unpatched") {
      continue;
    }
    out(
      `WARN DUPLICATE-FOUND-UNPATCHED [${r.specId}] ${r.path}#${r.index} count=${r.expectedCount} distinctive_literals=${quoteList(r.distinctiveLiterals)}`,
    );
    const runes = Array.from(r.find);
    out(`    find[:110]=${JSON.stringify(runes.slice(0, 110).join(""))}`);
    for (const c of r.candidates) {
      const tag = c.coveredBy.length > 0 ? `covered_by=${c.coveredBy.join(",")}` : "UNPATCHED";
      out(
        `    candidate ${c.chunk} matched=${quoteList(c.matchedLiterals)} exact=${c.exact} ${tag}`,
      );
      out(`      ${c.evidence}`);
    }
  }
  out("per-replacement dispositions:");
  for (const r of results) {
    const cand = r.candidates
      .map((c) => {
        const tag = c.coveredBy.length > 0 ? `covered:${c.coveredBy.join(",")}` : "UNPATCHED";
        return `${c.chunk}[${tag}]`;
      })
      .join(", ");
    out(
      `  [${r.specId}] ${r.path}#${r.index} ${r.disposition} (${r.reason}) lits=${quoteList(r.rawLiterals)} other_chunks=${cand === "" ? "-" : cand}`,
    );
  }
  for (const rf of replaceFileRecords) {
    out(`  [${rf.specId}] ${rf.path} skip:replace_file (no find scan)`);
  }
  return unpatched;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Load `dupscan-allowlist.json`; null when absent. Malformed is an error. */
export function loadDupAllowlist(dir: string): DupAllowEntry[] | null {
  const path = existsSync(join(dir, "dupscan-allowlist.json"))
    ? join(dir, "dupscan-allowlist.json")
    : join(dir, "registry", "dupscan-allowlist.json");
  let data: string;
  try {
    data = readFileSync(path, "utf8");
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") {
      return null;
    }
    throw new SpecError(`${path}: ${(err as Error).message}`);
  }
  let doc: unknown;
  try {
    doc = JSON.parse(data);
  } catch (err) {
    throw new SpecError(`${path}: invalid JSON: ${(err as Error).message}`);
  }
  if (!isRecord(doc)) {
    throw new SpecError(`${path}: top level must be an object`);
  }
  for (const key of Object.keys(doc)) {
    if (key !== "entries") {
      throw new SpecError(`${path}: unknown field ${JSON.stringify(key)}`);
    }
  }
  if (!Array.isArray(doc.entries)) {
    throw new SpecError(`${path}: 'entries' must be a list`);
  }
  const entries: DupAllowEntry[] = [];
  const seen = new Set<string>();
  for (let i = 0; i < doc.entries.length; i++) {
    const raw = doc.entries[i];
    const where = `${path}: entries[${i}]`;
    if (!isRecord(raw)) {
      throw new SpecError(`${where}: entry must be an object`);
    }
    for (const key of Object.keys(raw)) {
      if (
        key !== "specId" &&
        key !== "path" &&
        key !== "findSha256" &&
        key !== "candidateChunk" &&
        key !== "reason"
      ) {
        throw new SpecError(`${where}: unknown field ${JSON.stringify(key)}`);
      }
    }
    const specId = raw.specId;
    const entryPath = raw.path;
    const sha = typeof raw.findSha256 === "string" ? raw.findSha256.toLowerCase() : "";
    const candidateChunk = raw.candidateChunk;
    const reason = raw.reason;
    if (typeof specId !== "string" || specId === "") {
      throw new SpecError(`${where}: missing specId`);
    }
    if (typeof entryPath !== "string" || entryPath === "") {
      throw new SpecError(`${where}: missing path`);
    }
    if (!/^[0-9a-f]{64}$/.test(sha)) {
      throw new SpecError(`${where}: findSha256 must be 64 hex chars`);
    }
    if (typeof candidateChunk !== "string" || candidateChunk === "") {
      throw new SpecError(`${where}: missing candidateChunk`);
    }
    if (typeof reason !== "string" || reason === "") {
      throw new SpecError(`${where} (${specId} ${entryPath}): missing reason`);
    }
    const key = `${specId}\u0000${entryPath}\u0000${sha}\u0000${candidateChunk}`;
    if (seen.has(key)) {
      throw new SpecError(
        `${path}: duplicate allowlist entry for ${specId} ${entryPath} candidate ${candidateChunk}`,
      );
    }
    seen.add(key);
    entries.push({ specId, path: entryPath, findSha256: sha, candidateChunk, reason });
  }
  return entries;
}

/** Extract window-JS leaves as decoded strings (dupscan input shape). */
export function windowTexts(blobs: ReadonlyMap<string, Buffer>): Map<string, string> {
  const out = new Map<string, string>();
  for (const [path, blob] of blobs) {
    if (isWindowJS(path)) {
      out.set(path, blob.toString("utf8"));
    }
  }
  return out;
}

/** Mapping authored spec paths to stock leaves via the chunk map. */
export function pathResolver(
  blobs: ReadonlyMap<string, Buffer>,
  chunks: ReadonlyMap<string, string>,
): (path: string) => string {
  return (path: string) => {
    try {
      return resolveSpecPath(path, blobs, chunks);
    } catch {
      return path;
    }
  };
}

function dupAllowKey(spec: string, path: string, sha: string, candidate: string): string {
  return `${spec}\u0000${path}\u0000${sha}\u0000${candidate}`;
}

/** Uncovered dupscan candidates without an allowlist entry, in result order. */
export function dupscanUnallowed(
  results: readonly DupResult[],
  allow: readonly DupAllowEntry[],
  chunks: ReadonlyMap<string, string>,
): DupUnallowedWarning[] {
  const allowed = new Set(
    allow.map((entry) =>
      dupAllowKey(entry.specId, entry.path, entry.findSha256.toLowerCase(), entry.candidateChunk),
    ),
  );
  const out: DupUnallowedWarning[] = [];
  for (const r of results) {
    if (r.disposition !== "duplicate-found-unpatched") {
      continue;
    }
    const sha = findSha256(r.find);
    for (const c of r.candidates) {
      if (c.coveredBy.length > 0) {
        continue;
      }
      const addr = chunkAddressOf(c.chunk, chunks);
      const hit = [addr, c.chunk, nameAddressOf(c.chunk)].some((cand) =>
        allowed.has(dupAllowKey(r.specId, r.path, sha, cand)),
      );
      if (hit) {
        continue;
      }
      out.push({
        specId: r.specId,
        path: r.path,
        resolvedPath: r.resolvedPath,
        index: r.index,
        candidateLeaf: c.chunk,
        candidateAddress: addr,
        matchedLiterals: c.matchedLiterals,
        exact: c.exact,
      });
    }
  }
  return out;
}

/** Print the compact strict-dupes gate summary; returns unallowlisted count. */
export function printDuplicateGateReport(
  out: (line: string) => void,
  results: readonly DupResult[],
  allow: readonly DupAllowEntry[],
  chunks: ReadonlyMap<string, string>,
): number {
  let unpatched = 0;
  let uncovered = 0;
  for (const r of results) {
    if (r.disposition !== "duplicate-found-unpatched") {
      continue;
    }
    unpatched++;
    for (const c of r.candidates) {
      if (c.coveredBy.length === 0) {
        uncovered++;
      }
    }
  }
  const bad = dupscanUnallowed(results, allow, chunks);
  out(
    `dupscan gate: ${unpatched} replacement(s) duplicate-found-unpatched, ${uncovered} uncovered candidate(s), ${uncovered - bad.length} allowlisted, ${bad.length} unallowlisted`,
  );
  for (const w of bad) {
    out(
      `  DUP-UNALLOWED [${w.specId}] ${w.path}#${w.index} candidate=${w.candidateAddress} (${w.candidateLeaf}) exact=${w.exact} matched=${quoteList(w.matchedLiterals)}`,
    );
  }
  return bad.length;
}
