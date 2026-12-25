import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { Spec, SpecError } from "./types";

export const ANCHOR_LINT_MIN_LEN = 40;

export interface AnchorAllowEntry {
  specId: string;
  path: string;
  findSha256: string;
  reason: string;
}

export interface AnchorIssue {
  specId: string;
  path: string;
  index: number;
  length: number;
  findSha256: string;
  find: string;
}

export function findSha256(find: string): string {
  return createHash("sha256").update(find).digest("hex");
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Load `anchor-allowlist.json`; null when absent. Malformed is an error. */
export function loadAnchorAllowlist(dir: string): AnchorAllowEntry[] | null {
  const path = existsSync(join(dir, "anchor-allowlist.json"))
    ? join(dir, "anchor-allowlist.json")
    : join(dir, "registry", "anchor-allowlist.json");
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
  if (!isRecord(doc) || !Array.isArray(doc.entries)) {
    throw new SpecError(`${path}: 'entries' must be a list`);
  }
  const entries: AnchorAllowEntry[] = [];
  const seen = new Set<string>();
  for (let i = 0; i < doc.entries.length; i++) {
    const raw = doc.entries[i];
    const where = `${path}: entries[${i}]`;
    if (!isRecord(raw)) {
      throw new SpecError(`${where}: entry must be an object`);
    }
    const specId = raw.specId;
    const entryPath = raw.path;
    const sha = typeof raw.findSha256 === "string" ? raw.findSha256.toLowerCase() : "";
    const reason = raw.reason;
    if (typeof specId !== "string" || specId === "") {
      throw new SpecError(`${where}: missing specId`);
    }
    if (typeof entryPath !== "string" || entryPath === "") {
      throw new SpecError(`${where}: missing path`);
    }
    if (!/^[0-9a-f]{64}$/.test(sha)) {
      throw new SpecError(`${where}: findSha256 must be 64 hex characters`);
    }
    if (typeof reason !== "string" || reason === "") {
      throw new SpecError(`${where}: missing reason`);
    }
    const key = `${specId}\u0000${entryPath}\u0000${sha}`;
    if (seen.has(key)) {
      throw new SpecError(`${path}: duplicate allowlist entry for ${specId} ${entryPath}`);
    }
    seen.add(key);
    entries.push({ specId, path: entryPath, findSha256: sha, reason });
  }
  return entries;
}

export function countShortAnchors(selected: readonly Spec[], minLen = ANCHOR_LINT_MIN_LEN): number {
  let count = 0;
  for (const spec of selected) {
    for (const entry of spec.files) {
      for (const rule of entry.replacements ?? []) {
        if (Array.from(rule.find).length < minLen) {
          count++;
        }
      }
    }
  }
  return count;
}

export function lintAnchors(
  selected: readonly Spec[],
  allow: readonly AnchorAllowEntry[],
  minLen = ANCHOR_LINT_MIN_LEN,
): AnchorIssue[] {
  const allowed = new Set(
    allow.map(
      (entry) => `${entry.specId}\u0000${entry.path}\u0000${entry.findSha256.toLowerCase()}`,
    ),
  );
  const issues: AnchorIssue[] = [];
  for (const spec of selected) {
    for (const entry of spec.files) {
      for (let i = 0; i < (entry.replacements?.length ?? 0); i++) {
        const rule = entry.replacements?.[i];
        if (!rule) {
          continue;
        }
        const length = Array.from(rule.find).length;
        if (length >= minLen) {
          continue;
        }
        const sha = findSha256(rule.find);
        if (allowed.has(`${spec.id}\u0000${entry.path}\u0000${sha}`)) {
          continue;
        }
        issues.push({
          specId: spec.id,
          path: entry.path,
          index: i,
          length,
          findSha256: sha,
          find: rule.find,
        });
      }
    }
  }
  return issues;
}

export function formatAnchorReport(
  selected: readonly Spec[],
  allow: readonly AnchorAllowEntry[],
  minLen = ANCHOR_LINT_MIN_LEN,
): { lines: string[]; unallowlisted: number } {
  const short = countShortAnchors(selected, minLen);
  const issues = lintAnchors(selected, allow, minLen);
  const lines = [
    `anchor lint: ${short} find(s) < ${minLen} chars, ${short - issues.length} allowlisted, ${issues.length} unallowlisted`,
  ];
  for (const issue of issues) {
    const chars = Array.from(issue.find);
    const preview = chars.length > 60 ? `${chars.slice(0, 60).join("")}...` : issue.find;
    lines.push(
      `  SHORT-UNALLOWED [${issue.specId}] ${issue.path}#${issue.index} len=${issue.length} sha256=${issue.findSha256.slice(0, 12)} find=${JSON.stringify(preview)}`,
    );
  }
  return { lines, unallowlisted: issues.length };
}
