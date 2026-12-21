import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

import { isInside } from "../util/path";
import { normalizeModuleFile, parseManifest } from "./manifest";

export type SyncErrorKind = "usage" | "verify";

export class SyncError extends Error {
  readonly kind: SyncErrorKind;

  constructor(kind: SyncErrorKind, message: string) {
    super(message);
    this.name = "SyncError";
    this.kind = kind;
  }
}

export type SyncAction = "create" | "overwrite" | "unchanged";

export interface SyncOptions {
  /** Layout root holding manifest.json + modules/. */
  sourceRoot: string;
  /** Destination `_patchmods` dir (required). */
  destRoot: string;
  /** Resolved live Studio install dir for the guard. */
  liveInstall?: string;
  allowLive?: boolean;
  apply?: boolean;
  out?: (line: string) => void;
}

export interface SyncPlanEntry {
  rel: string;
  src: string;
  dst: string;
  bytes: number;
  sha256: string;
  action: SyncAction;
}

export interface SyncResult {
  plan: SyncPlanEntry[];
  preserved: string[];
  staleManaged: string[];
  orphans: string[];
  wrote: boolean;
}

function sha256(data: Buffer): string {
  return createHash("sha256").update(data).digest("hex");
}

function walkFiles(root: string): string[] {
  const out: string[] = [];
  const visit = (dir: string, prefix: string): void => {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      const rel = prefix === "" ? entry.name : `${prefix}/${entry.name}`;
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        visit(full, rel);
      } else if (entry.isFile()) {
        out.push(rel);
      }
    }
  };
  visit(root, "");
  return out;
}

/** Quote a scalar the way the Go/JS diagnostics used to. */
function valueStr(value: unknown): string {
  if (value === undefined || value === null) {
    return "null";
  }
  if (typeof value === "string") {
    return JSON.stringify(value);
  }
  return String(value);
}

/**
 * Copy manifest.json + modules/*.js from the source layout root to the
 * destination `_patchmods` dir, SHA-256 verifying every copied file.
 *
 * Dry-run is the default and writes nothing (not even the dest dir).
 * Unknown destination files are preserved and listed; nothing is ever
 * deleted.
 */
export function syncPatchmods(options: SyncOptions): SyncResult {
  const out = options.out ?? (() => {});
  if (!options.destRoot) {
    throw new SyncError("usage", "--dest is required");
  }
  const sourceRoot = resolve(options.sourceRoot);
  const destRoot = resolve(options.destRoot);
  const liveInstall = resolve(options.liveInstall ?? "");

  if (isInside(destRoot, liveInstall) && !options.allowLive) {
    throw new SyncError(
      "usage",
      `refusing destination inside the live Craftland Studio install: ${destRoot} ` +
        "(pass --allow-live only for an explicit parent-approved live sync; " +
        "the default is a staging/throwaway dest such as staging/_patchmods)",
    );
  }

  const manifestSrc = join(sourceRoot, "manifest.json");
  let manifestData: Buffer;
  try {
    manifestData = readFileSync(manifestSrc);
  } catch (err) {
    throw new SyncError(
      "usage",
      `source manifest not found: ${manifestSrc}: ${(err as Error).message}`,
    );
  }
  let manifest;
  try {
    manifest = parseManifest(manifestData.toString("utf8"), manifestSrc);
  } catch (err) {
    throw new SyncError(
      "usage",
      `source manifest unparseable (${manifestSrc}): ${(err as Error).message}`,
    );
  }

  const modulesDir = join(sourceRoot, "modules");
  if (!existsSync(modulesDir) || !statSync(modulesDir).isDirectory()) {
    throw new SyncError("usage", `source modules dir not found: ${modulesDir}`);
  }
  const jsNames = readdirSync(modulesDir, { withFileTypes: true })
    .filter((entry) => entry.isFile() && entry.name.endsWith(".js"))
    .map((entry) => entry.name)
    .sort();

  const listed = manifest.modules.map((mod) => mod.file);
  const jsSet = new Set(jsNames);
  for (const file of listed) {
    const normalized = normalizeModuleFile(file);
    const name = normalized.slice(normalized.lastIndexOf("/") + 1);
    if (`modules/${name}` !== normalized || !jsSet.has(name)) {
      throw new SyncError(
        "usage",
        `manifest module file ${JSON.stringify(file)} has no matching modules/${name} in source`,
      );
    }
  }
  const listedNameSet = new Set(
    listed.map((file) => normalizeModuleFile(file).split("/").pop() as string),
  );
  const listedNames = [...listedNameSet].sort();
  const orphans = jsNames.filter((name) => !listedNameSet.has(name));
  if (orphans.length > 0) {
    out(
      `NOTE: modules/*.js not listed in manifest (will still sync, loader will ignore them): ${orphans.join(", ")}`,
    );
  }

  if (destRoot === sourceRoot) {
    throw new SyncError("usage", `refusing --dest equal to the source layout root: ${destRoot}`);
  }

  const managedRel = ["manifest.json", ...jsNames.map((name) => `modules/${name}`)];
  const plan: SyncPlanEntry[] = [];
  const plannedData = new Map<string, Buffer>();
  for (const rel of managedRel) {
    const src = join(sourceRoot, ...rel.split("/"));
    let data: Buffer;
    try {
      data = readFileSync(src);
    } catch (err) {
      throw new SyncError(
        "usage",
        `managed source file missing: ${src}: ${(err as Error).message}`,
      );
    }
    plannedData.set(rel, data);
    const sha = sha256(data);
    const dst = join(destRoot, ...rel.split("/"));
    let action: SyncAction = "create";
    if (existsSync(dst)) {
      try {
        action = sha256(readFileSync(dst)) === sha ? "unchanged" : "overwrite";
      } catch {
        action = "overwrite";
      }
    }
    plan.push({ rel, src, dst, bytes: data.length, sha256: sha, action });
  }

  out("sync_patchmods plan");
  const modulesList = listedNames.length > 0 ? listedNames.join(", ") : "(none)";
  out(
    `  source:      ${sourceRoot} (manifest version=${valueStr(manifest.version)} stockPackage=${valueStr(manifest.stockPackage)} modules=${modulesList})`,
  );
  out(`  destination: ${destRoot}`);
  const liveSuffix = isInside(destRoot, liveInstall)
    ? "  <-- destination IS inside live install (--allow-live given)"
    : "";
  out(`  live install dir: ${liveInstall}${liveSuffix}`);
  out(
    `  mode: ${options.apply ? "APPLY (will write)" : "DRY-RUN (no writes; pass --apply to write)"}`,
  );
  for (const entry of plan) {
    const rel = entry.rel.padEnd(28);
    out(
      `  ${rel} -> ${rel} ${String(entry.bytes).padStart(8)} bytes sha256=${entry.sha256.slice(0, 16)}... ${entry.action.toUpperCase()}`,
    );
  }

  const managedSet = new Set(managedRel);
  const preserved: string[] = [];
  const staleManaged: string[] = [];
  if (existsSync(destRoot) && statSync(destRoot).isDirectory()) {
    for (const relPosix of walkFiles(destRoot)) {
      if (managedSet.has(relPosix)) {
        continue;
      }
      if (relPosix.startsWith("modules/") && relPosix.endsWith(".js")) {
        staleManaged.push(relPosix);
      } else {
        preserved.push(relPosix);
      }
    }
  }
  preserved.sort();
  staleManaged.sort();
  for (const rel of preserved) {
    out(`  PRESERVE (unknown file, untouched): ${rel}`);
  }
  for (const rel of staleManaged) {
    out(`  PRESERVE (modules/*.js not in source/manifest, untouched): ${rel}`);
  }

  if (!options.apply) {
    out("DRY-RUN: no files written. Re-run with --apply to copy + SHA256-verify.");
    return { plan, preserved, staleManaged, orphans, wrote: false };
  }

  for (const entry of plan) {
    if (entry.action === "unchanged") {
      continue;
    }
    mkdirSync(dirname(entry.dst), { recursive: true });
    writeFileSync(entry.dst, plannedData.get(entry.rel) as Buffer);
  }

  const failures: string[] = [];
  for (const entry of plan) {
    let got: string;
    try {
      got = sha256(readFileSync(entry.dst));
    } catch {
      failures.push(`${entry.rel}: missing after copy`);
      continue;
    }
    const ok = got === entry.sha256;
    out(`  VERIFY ${ok ? "OK  " : "FAIL"} ${entry.rel} sha256=${got}`);
    if (!ok) {
      failures.push(`${entry.rel}: sha256 mismatch source=${entry.sha256} dest=${got}`);
    }
  }
  if (failures.length > 0) {
    out("SYNC FAILED (hash verification):");
    for (const failure of failures) {
      out(`  - ${failure}`);
    }
    throw new SyncError("verify", "sync hash verification failed");
  }
  out(
    `SYNC OK: ${plan.length} file(s) in ${destRoot} hash-verified against ${sourceRoot} (nothing deleted)`,
  );
  return { plan, preserved, staleManaged, orphans, wrote: true };
}
