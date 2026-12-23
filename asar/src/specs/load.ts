import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative, sep } from "node:path";

import {
  FileEntry,
  MAX_SPEC_FORMAT,
  Replacement,
  ReplaceFile,
  Spec,
  SpecError,
  isAuxSpecFile,
} from "./types";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function nonEmptyString(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "";
}

function isHex64(value: string): boolean {
  return /^[0-9a-f]{64}$/i.test(value);
}

function previewFind(find: string, limit = 90): string {
  const chars = Array.from(find);
  return chars.length > limit
    ? `${JSON.stringify(chars.slice(0, limit).join(""))}...`
    : JSON.stringify(find);
}

function specFilePaths(dir: string): string[] {
  const out: string[] = [];
  const walk = (current: string): void => {
    let entries;
    try {
      entries = readdirSync(current, { withFileTypes: true });
    } catch (err) {
      throw new SpecError(`specs dir not found: ${dir}: ${(err as Error).message}`);
    }
    for (const entry of [...entries].sort((a, b) => a.name.localeCompare(b.name))) {
      const full = join(current, entry.name);
      if (entry.isDirectory()) {
        walk(full);
      } else if (entry.isFile() && entry.name.endsWith(".json") && !isAuxSpecFile(entry.name)) {
        out.push(full);
      }
    }
  };
  walk(dir);
  return out.sort();
}

function parseOptionalString(raw: unknown): string | undefined {
  return nonEmptyString(raw) ? (raw as string) : undefined;
}

function parseOptionalStringList(
  raw: unknown,
  field: string,
  path: string,
  errors: string[],
): string[] | undefined {
  if (raw === undefined) {
    return undefined;
  }
  if (!Array.isArray(raw) || !raw.every((item) => typeof item === "string" && item !== "")) {
    errors.push(`${path}: '${field}' must be a list of non-empty strings`);
    return undefined;
  }
  return raw as string[];
}

function parseReplacement(raw: unknown, where: string, errors: string[]): Replacement | undefined {
  if (!isRecord(raw)) {
    errors.push(`${where}: replacement must be an object`);
    return undefined;
  }
  const find = raw.find;
  const replace = raw.replace;
  if (!nonEmptyString(find)) {
    errors.push(`${where}: missing or empty 'find'`);
  }
  if (typeof replace !== "string") {
    errors.push(`${where}: missing string 'replace'`);
  }
  if (!Object.prototype.hasOwnProperty.call(raw, "count")) {
    errors.push(`${where}: missing 'count'`);
  } else if (typeof raw.count !== "number" || !Number.isInteger(raw.count) || raw.count < 1) {
    errors.push(`${where}: 'count' must be an integer >= 1`);
  }
  if (errors.length > 0) {
    return undefined;
  }
  return {
    find: find as string,
    replace: replace as string,
    count: raw.count as number,
  };
}

function parseReplaceFile(raw: unknown, where: string, errors: string[]): ReplaceFile | undefined {
  if (!isRecord(raw)) {
    errors.push(`${where}: 'replace_file' must be an object`);
    return undefined;
  }
  if (!nonEmptyString(raw.source)) {
    errors.push(`${where}: 'replace_file.source' must be a non-empty string`);
  }
  if (!nonEmptyString(raw.sha256) || !isHex64(raw.sha256)) {
    errors.push(`${where}: 'replace_file.sha256' must be 64 hex characters`);
  }
  if (errors.length > 0) {
    return undefined;
  }
  return { source: raw.source as string, sha256: (raw.sha256 as string).toLowerCase() };
}

function parseFileEntry(raw: unknown, where: string, errors: string[]): FileEntry | undefined {
  if (!isRecord(raw)) {
    errors.push(`${where}: file entry must be an object`);
    return undefined;
  }
  const path = raw.path;
  if (!nonEmptyString(path)) {
    errors.push(`${where}: missing or empty 'path'`);
  }
  const hasReplacements = Object.prototype.hasOwnProperty.call(raw, "replacements");
  const hasReplaceFile = Object.prototype.hasOwnProperty.call(raw, "replace_file");
  if (hasReplacements === hasReplaceFile) {
    errors.push(`${where}: give exactly one of 'replacements' / 'replace_file'`);
    return undefined;
  }
  if (hasReplaceFile) {
    const replaceFile = parseReplaceFile(raw.replace_file, where, errors);
    if (!replaceFile || errors.length > 0) {
      return undefined;
    }
    return { path: path as string, replace_file: replaceFile };
  }
  if (!Array.isArray(raw.replacements) || raw.replacements.length === 0) {
    errors.push(`${where}: 'replacements' must be a non-empty list`);
    return undefined;
  }
  const seen = new Map<string, number>();
  const replacements: Replacement[] = [];
  for (let i = 0; i < raw.replacements.length; i++) {
    const itemWhere = `${where} replacements[${i}]`;
    const replacement = parseReplacement(raw.replacements[i], itemWhere, errors);
    if (!replacement) {
      continue;
    }
    const previous = seen.get(replacement.find);
    if (previous !== undefined) {
      errors.push(`${itemWhere}: duplicate 'find' (first at replacements[${previous}])`);
      continue;
    }
    seen.set(replacement.find, i);
    replacements.push(replacement);
  }
  if (replacements.length !== raw.replacements.length) {
    return undefined;
  }
  return { path: path as string, replacements };
}

function parseSpec(raw: unknown, path: string, errors: string[]): Spec | undefined {
  if (!isRecord(raw)) {
    errors.push(`${path}: top level must be a JSON object`);
    return undefined;
  }
  const format = raw.format ?? 0;
  if (
    typeof format !== "number" ||
    !Number.isInteger(format) ||
    format < 0 ||
    format > MAX_SPEC_FORMAT
  ) {
    errors.push(`${path}: unsupported spec format ${String(format)} (max ${MAX_SPEC_FORMAT})`);
  }
  if (!nonEmptyString(raw.id)) {
    errors.push(`${path}: missing or empty 'id'`);
  }
  if (!nonEmptyString(raw.title)) {
    errors.push(`${path}: missing or empty 'title'`);
  }
  if (!nonEmptyString(raw.risk)) {
    errors.push(`${path}: missing or empty 'risk'`);
  }
  const status = parseOptionalString(raw.status);
  const kind = parseOptionalString(raw.kind);
  const description = parseOptionalString(raw.description);
  const retiredReason = parseOptionalString(raw.retiredReason);
  const retiredDate = parseOptionalString(raw.retiredDate);
  const dependsOn = parseOptionalStringList(raw.dependsOn, "dependsOn", path, errors);
  const conflictsWith = parseOptionalStringList(raw.conflictsWith, "conflictsWith", path, errors);
  const evidence = parseOptionalStringList(raw.evidence, "evidence", path, errors);
  if (errors.length > 0) {
    return undefined;
  }
  if (!Array.isArray(raw.files) || raw.files.length === 0) {
    errors.push(`${path}: 'files' must be a non-empty list`);
    return undefined;
  }
  const files: FileEntry[] = [];
  for (let i = 0; i < raw.files.length; i++) {
    const entry = parseFileEntry(raw.files[i], `${path}: files[${i}]`, errors);
    if (entry) {
      files.push(entry);
    }
  }
  if (errors.length > 0) {
    return undefined;
  }
  return {
    format: format as number,
    id: raw.id as string,
    title: raw.title as string,
    risk: raw.risk as string,
    ...(status !== undefined ? { status } : {}),
    ...(kind !== undefined ? { kind } : {}),
    ...(description !== undefined ? { description } : {}),
    ...(retiredReason !== undefined ? { retiredReason } : {}),
    ...(retiredDate !== undefined ? { retiredDate } : {}),
    ...(dependsOn !== undefined ? { dependsOn } : {}),
    ...(conflictsWith !== undefined ? { conflictsWith } : {}),
    ...(evidence !== undefined ? { evidence } : {}),
    files,
    source: path,
  };
}

/** Load and validate one spec file (used by the loader spec tooling). */
export function loadSpecFile(path: string): Spec {
  let raw: unknown;
  try {
    raw = JSON.parse(readFileSync(path, "utf8"));
  } catch (err) {
    throw new SpecError(`${path}: invalid JSON: ${(err as Error).message}`);
  }
  const errors: string[] = [];
  const spec = parseSpec(raw, path, errors);
  if (!spec) {
    throw new SpecError(errors.join("\n"));
  }
  return spec;
}

/** Load and validate every patch spec in a directory (recursive catalog). */
export function loadSpecs(dir: string): Spec[] {
  const paths = specFilePaths(dir);
  if (paths.length === 0) {
    throw new SpecError(`no *.json specs found in ${dir}`);
  }
  const specs: Spec[] = [];
  const seen = new Map<string, string>();
  for (const path of paths) {
    let raw: unknown;
    try {
      raw = JSON.parse(readFileSync(path, "utf8"));
    } catch (err) {
      throw new SpecError(`${path}: invalid JSON: ${(err as Error).message}`);
    }
    const errors: string[] = [];
    const spec = parseSpec(raw, path, errors);
    if (!spec) {
      throw new SpecError(errors.join("\n"));
    }
    const previous = seen.get(spec.id);
    if (previous) {
      throw new SpecError(`duplicate spec id '${spec.id}' in ${previous} and ${path}`);
    }
    seen.set(spec.id, path);
    specs.push(spec);
  }
  return specs;
}

/** Validate a directory and return all errors instead of throwing. */
export function validateSpecs(dir: string): string[] {
  let paths: string[];
  try {
    paths = specFilePaths(dir);
  } catch (err) {
    return [(err as Error).message];
  }
  if (paths.length === 0) {
    return [`no *.json specs found in ${dir}`];
  }
  const errors: string[] = [];
  const seen = new Map<string, string>();
  for (const path of paths) {
    let raw: unknown;
    try {
      raw = JSON.parse(readFileSync(path, "utf8"));
    } catch (err) {
      errors.push(`${path}: invalid JSON: ${(err as Error).message}`);
      continue;
    }
    const local: string[] = [];
    const spec = parseSpec(raw, path, local);
    errors.push(...local);
    if (!spec) {
      continue;
    }
    const previous = seen.get(spec.id);
    if (previous) {
      errors.push(`duplicate spec id '${spec.id}' in ${previous} and ${path}`);
    } else {
      seen.set(spec.id, path);
    }
    const rel = relative(dir, path).split(sep).join("/");
    const retired = spec.status === "retired" || rel.startsWith("retired/");
    if (retired) {
      if (!spec.retiredReason) {
        errors.push(
          `${path}: retired spec must carry 'retiredReason' (why it was turned off, with evidence)`,
        );
      }
      if (!spec.retiredDate) {
        errors.push(`${path}: retired spec must carry 'retiredDate' (YYYY-MM-DD)`);
      } else if (!/^\d{4}-\d{2}-\d{2}$/.test(spec.retiredDate)) {
        errors.push(
          `${path}: 'retiredDate' must be YYYY-MM-DD, got ${JSON.stringify(spec.retiredDate)}`,
        );
      }
    }
  }
  return errors;
}

/** Read `active.json`; present=false when the file is absent. */
export function activeSelection(dir: string): { ids: string[]; present: boolean } {
  const path = join(dir, "active.json");
  let data: string;
  try {
    if (!statSync(path).isFile()) {
      return { ids: [], present: false };
    }
    data = readFileSync(path, "utf8");
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") {
      return { ids: [], present: false };
    }
    throw new SpecError(`active.json: ${(err as Error).message}`);
  }
  let doc: unknown;
  try {
    doc = JSON.parse(data);
  } catch (err) {
    throw new SpecError(`active.json: invalid JSON: ${(err as Error).message}`);
  }
  if (
    !isRecord(doc) ||
    !Array.isArray(doc.selected) ||
    doc.selected.length === 0 ||
    !doc.selected.every((id) => typeof id === "string" && id.length > 0)
  ) {
    throw new SpecError("active.json: 'selected' must be a non-empty list of strings");
  }
  return { ids: doc.selected as string[], present: true };
}

export function idsOf(specs: readonly Spec[]): string[] {
  return specs.map((spec) => spec.id);
}

export function selectSpecs(
  all: readonly Spec[],
  only: readonly string[] = [],
  exclude: readonly string[] = [],
): { selected: Spec[]; skipped: string[] } {
  const known = new Set(all.map((spec) => spec.id));
  for (const id of [...exclude, ...only]) {
    if (!known.has(id)) {
      throw new SpecError(`unknown spec id '${id}' (known: ${idsOf(all).join(", ")})`);
    }
  }
  const onlySet = new Set(only);
  const excludeSet = new Set(exclude);
  const selected: Spec[] = [];
  const skipped: string[] = [];
  for (const spec of all) {
    const keep = (onlySet.size === 0 || onlySet.has(spec.id)) && !excludeSet.has(spec.id);
    if (keep) {
      selected.push(spec);
    } else {
      skipped.push(spec.id);
    }
  }
  return { selected, skipped };
}

export function selectActive(
  all: readonly Spec[],
  ids: readonly string[],
): { selected: Spec[]; skipped: string[] } {
  const byID = new Map(all.map((spec) => [spec.id, spec]));
  const seen = new Set<string>();
  const selected: Spec[] = [];
  for (const id of ids) {
    if (seen.has(id)) {
      throw new SpecError(`active.json: duplicate selected id '${id}'`);
    }
    seen.add(id);
    const spec = byID.get(id);
    if (!spec) {
      throw new SpecError(`active.json: unknown spec id '${id}' (known: ${idsOf(all).join(", ")})`);
    }
    selected.push(spec);
  }
  const skipped = all.filter((spec) => !seen.has(spec.id)).map((spec) => spec.id);
  return { selected, skipped };
}
