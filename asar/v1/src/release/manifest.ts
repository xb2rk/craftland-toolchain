import { createHash } from "node:crypto";
import { closeSync, openSync, readFileSync, readSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

export interface ManifestArtifact {
  file: string;
  sha256: string;
  mode?: string;
  size?: number;
}

export interface ManifestStock {
  app_asar?: ManifestArtifact;
  fccompile_real?: ManifestArtifact;
  fccompile_real_live?: ManifestArtifact;
}

export interface ManifestRuntimeFile {
  path: string;
  sha256: string;
  size: number;
}

export interface Manifest {
  features: string[];
  version: string;
  artifacts: Record<string, ManifestArtifact>;
  stock: ManifestStock;
  /** Managed `_patchmods` inventory pin; omitted on legacy manifests. */
  runtime?: ManifestRuntimeFile[];
  raw: Record<string, unknown>;
}

export interface ArtifactDigest {
  sha256: string;
  size: number;
}

export interface RuntimePinCheck {
  inventory: ManifestRuntimeFile[];
  /** False when the manifest is a legacy pin without a runtime inventory. */
  pinned: boolean;
}

export class ReleaseManifestError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ReleaseManifestError";
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function comparePaths(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

function parseArtifact(value: unknown, where: string): ManifestArtifact {
  if (!isRecord(value)) {
    throw new ReleaseManifestError(`${where} must be an object`);
  }
  if (typeof value.file !== "string") {
    throw new ReleaseManifestError(`${where}.file must be a string`);
  }
  if (typeof value.sha256 !== "string") {
    throw new ReleaseManifestError(`${where}.sha256 must be a string`);
  }
  if (value.mode !== undefined && typeof value.mode !== "string") {
    throw new ReleaseManifestError(`${where}.mode must be a string when present`);
  }
  if (
    value.size !== undefined &&
    (typeof value.size !== "number" || !Number.isFinite(value.size) || value.size < 0)
  ) {
    throw new ReleaseManifestError(`${where}.size must be a non-negative number when present`);
  }
  const artifact: ManifestArtifact = { file: value.file, sha256: value.sha256 };
  if (value.mode !== undefined) {
    artifact.mode = value.mode;
  }
  if (value.size !== undefined) {
    artifact.size = value.size;
  }
  return artifact;
}

function parseRuntimeFile(value: unknown, where: string): ManifestRuntimeFile {
  if (!isRecord(value)) {
    throw new ReleaseManifestError(`${where} must be an object`);
  }
  if (typeof value.path !== "string" || value.path === "") {
    throw new ReleaseManifestError(`${where}.path must be a non-empty string`);
  }
  if (typeof value.sha256 !== "string" || value.sha256 === "") {
    throw new ReleaseManifestError(`${where}.sha256 must be a non-empty string`);
  }
  if (typeof value.size !== "number" || !Number.isInteger(value.size) || value.size < 0) {
    throw new ReleaseManifestError(`${where}.size must be a non-negative integer`);
  }
  return { path: value.path, sha256: value.sha256, size: value.size };
}

/** Load and validate one `releases/<version>.json` manifest. */
export function loadManifest(path: string): Manifest {
  let raw: unknown;
  try {
    raw = JSON.parse(readFileSync(path, "utf8"));
  } catch (err) {
    throw new ReleaseManifestError(`${path}: ${(err as Error).message}`);
  }
  if (!isRecord(raw)) {
    throw new ReleaseManifestError(`${path}: manifest top level must be a JSON object`);
  }
  if (typeof raw.version !== "string") {
    throw new ReleaseManifestError(`${path}: version must be a string`);
  }
  if (!isRecord(raw.artifacts)) {
    throw new ReleaseManifestError(`${path}: artifacts must be an object`);
  }
  const artifacts: Record<string, ManifestArtifact> = {};
  for (const [name, value] of Object.entries(raw.artifacts)) {
    artifacts[name] = parseArtifact(value, `${path}: artifacts.${name}`);
  }
  if (!isRecord(raw.stock)) {
    throw new ReleaseManifestError(`${path}: stock must be an object`);
  }
  const stock: ManifestStock = {};
  for (const name of ["app_asar", "fccompile_real", "fccompile_real_live"] as const) {
    const value = raw.stock[name];
    if (value !== undefined) {
      stock[name] = parseArtifact(value, `${path}: stock.${name}`);
    }
  }
  let features: string[] = [];
  if (raw.features !== undefined) {
    if (!Array.isArray(raw.features) || raw.features.some((item) => typeof item !== "string")) {
      throw new ReleaseManifestError(`${path}: features must be an array of strings`);
    }
    features = raw.features.slice();
  }
  let runtime: ManifestRuntimeFile[] | undefined;
  if (raw.runtime !== undefined) {
    if (!Array.isArray(raw.runtime)) {
      throw new ReleaseManifestError(`${path}: runtime must be an array`);
    }
    runtime = raw.runtime.map((entry, index) =>
      parseRuntimeFile(entry, `${path}: runtime[${index}]`),
    );
  }
  const manifest: Manifest = {
    features,
    version: raw.version,
    artifacts,
    stock,
    raw,
  };
  if (runtime !== undefined) {
    manifest.runtime = runtime;
  }
  return manifest;
}

/** Return the genuine compiler pin, rejecting conflicting parked/live pins. */
export function compilerSha(stock: ManifestStock): string {
  const parked = stock.fccompile_real?.sha256 ?? "";
  const live = stock.fccompile_real_live?.sha256 ?? "";
  if (parked !== "" && live !== "" && parked.toLowerCase() !== live.toLowerCase()) {
    throw new ReleaseManifestError("conflicting genuine compiler pins");
  }
  return parked !== "" ? parked : live;
}

/** Stream one file through SHA-256 and return lowercase hex. */
export function sha256File(path: string): string {
  const hash = createHash("sha256");
  const fd = openSync(path, "r");
  const buffer = Buffer.allocUnsafe(1024 * 1024);
  try {
    for (;;) {
      const read = readSync(fd, buffer, 0, buffer.length, null);
      if (read === 0) {
        break;
      }
      hash.update(buffer.subarray(0, read));
    }
  } finally {
    closeSync(fd);
  }
  return hash.digest("hex");
}

/**
 * Verify a file against one manifest artifact pin. Checks SHA-256 and,
 * when the manifest records a positive size, the exact byte size.
 */
export function verifyArtifactPin(
  filePath: string,
  artifact: ManifestArtifact,
  label: string = artifact.file,
): ArtifactDigest {
  if (artifact.sha256 === "") {
    throw new ReleaseManifestError(`missing sha256 pin for ${label}`);
  }
  const actual: ArtifactDigest = {
    sha256: sha256File(filePath),
    size: statSync(filePath).size,
  };
  const problems: string[] = [];
  if (actual.sha256.toLowerCase() !== artifact.sha256.toLowerCase()) {
    problems.push(`sha256 expected ${artifact.sha256}, got ${actual.sha256}`);
  }
  if (artifact.size !== undefined && artifact.size > 0 && actual.size !== artifact.size) {
    problems.push(`size expected ${artifact.size}, got ${actual.size}`);
  }
  if (problems.length > 0) {
    throw new ReleaseManifestError(
      `artifact pin mismatch for ${label} (${filePath}): ${problems.join("; ")}`,
    );
  }
  return actual;
}

/**
 * Verify a release candidate against its manifest pin, optionally
 * requiring the manifest version to match an expected version.
 */
export function verifyCandidateArtifact(
  manifest: Manifest,
  candidatePath: string,
  options: { expectedVersion?: string; artifactName?: string } = {},
): ArtifactDigest {
  const artifactName = options.artifactName ?? "app_asar_candidate";
  if (options.expectedVersion !== undefined && manifest.version !== options.expectedVersion) {
    throw new ReleaseManifestError(
      `release manifest version ${manifest.version} does not match expected ${options.expectedVersion}`,
    );
  }
  const artifact = manifest.artifacts[artifactName];
  if (!artifact || artifact.sha256 === "") {
    throw new ReleaseManifestError(`missing release artifact pin "${artifactName}"`);
  }
  return verifyArtifactPin(candidatePath, artifact, artifactName);
}

export function normalizeRuntimePath(path: string): string {
  return path.replace(/\\/g, "/");
}

function walkRuntime(dir: string, prefix: string, out: ManifestRuntimeFile[]): void {
  const entries = readdirSync(dir, { withFileTypes: true });
  entries.sort((a, b) => comparePaths(a.name, b.name));
  for (const entry of entries) {
    const rel = prefix === "" ? entry.name : `${prefix}/${entry.name}`;
    const abs = join(dir, entry.name);
    if (entry.isDirectory()) {
      walkRuntime(abs, rel, out);
      continue;
    }
    if (!entry.isFile()) {
      continue;
    }
    if (rel === "DISABLE") {
      continue;
    }
    out.push({
      path: rel,
      sha256: sha256File(abs),
      size: statSync(abs).size,
    });
  }
}

/**
 * Walk a staged `_patchmods` tree and return its sorted managed
 * inventory. Root-level `DISABLE` is user data and excluded; a nested
 * `DISABLE` file is managed payload.
 */
export function inventoryRuntime(dir: string): ManifestRuntimeFile[] {
  let info;
  try {
    info = statSync(dir);
  } catch (err) {
    throw new ReleaseManifestError(`${dir}: ${(err as Error).message}`);
  }
  if (!info.isDirectory()) {
    throw new ReleaseManifestError(`${dir}: not a directory`);
  }
  const out: ManifestRuntimeFile[] = [];
  walkRuntime(dir, "", out);
  out.sort((a, b) => comparePaths(a.path, b.path));
  return out;
}

function joinFirstFew(paths: readonly string[]): string {
  const maxNamed = 3;
  if (paths.length > maxNamed) {
    return `${paths.slice(0, maxNamed).join(", ")}, +${paths.length - maxNamed} more`;
  }
  return paths.join(", ");
}

function verifyInventoryEntries(
  actual: readonly ManifestRuntimeFile[],
  inventory: readonly ManifestRuntimeFile[],
): void {
  const actualByPath = new Map<string, ManifestRuntimeFile>();
  for (const file of actual) {
    actualByPath.set(file.path, file);
  }
  const wantByPath = new Map<string, ManifestRuntimeFile>();
  for (const file of inventory) {
    wantByPath.set(normalizeRuntimePath(file.path), file);
  }
  const missing: string[] = [];
  const mismatch: string[] = [];
  for (const [path, want] of wantByPath) {
    const got = actualByPath.get(path);
    if (!got) {
      missing.push(path);
      continue;
    }
    if (got.sha256.toLowerCase() !== want.sha256.toLowerCase() || got.size !== want.size) {
      mismatch.push(path);
    }
  }
  const extra: string[] = [];
  for (const path of actualByPath.keys()) {
    if (!wantByPath.has(path)) {
      extra.push(path);
    }
  }
  if (missing.length === 0 && mismatch.length === 0 && extra.length === 0) {
    return;
  }
  missing.sort(comparePaths);
  mismatch.sort(comparePaths);
  extra.sort(comparePaths);
  const parts: string[] = [];
  if (missing.length > 0) {
    parts.push(`missing [${joinFirstFew(missing)}]`);
  }
  if (mismatch.length > 0) {
    parts.push(`mismatch [${joinFirstFew(mismatch)}]`);
  }
  if (extra.length > 0) {
    parts.push(`extra [${joinFirstFew(extra)}]`);
  }
  throw new ReleaseManifestError(`runtime inventory mismatch: ${parts.join("; ")}`);
}

/**
 * Check a directory against an explicit runtime inventory: every
 * pinned file present with matching SHA-256/size, and no extra managed
 * files. Errors name offending paths deterministically.
 */
export function verifyRuntimeInventory(
  dir: string,
  inventory: readonly ManifestRuntimeFile[],
): void {
  verifyInventoryEntries(inventoryRuntime(dir), inventory);
}

/**
 * Check a directory against the manifest's runtime pin. Legacy
 * manifests without a runtime inventory are accepted as unpinned but
 * still return the actual inventory so callers can build evidence.
 */
export function verifyManifestRuntimePin(dir: string, manifest: Manifest): RuntimePinCheck {
  const actual = inventoryRuntime(dir);
  if (!manifest.runtime || manifest.runtime.length === 0) {
    return { inventory: actual, pinned: false };
  }
  verifyInventoryEntries(actual, manifest.runtime);
  return { inventory: actual, pinned: true };
}
