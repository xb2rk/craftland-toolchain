export interface Replacement {
  find: string;
  replace: string;
  count?: number;
}

export interface ReplaceFile {
  source: string;
  sha256: string;
}

export interface FileEntry {
  path: string;
  kind?: string;
  replacements?: Replacement[];
  replace_file?: ReplaceFile;
}

export interface Spec {
  format?: number;
  id: string;
  /** Short name of the patch (one line). Long explanations go in `description`. */
  title: string;
  /** What the patch does and why, plus what breaks or degrades when it is off. */
  description?: string;
  risk: string;
  /** Lifecycle bucket, e.g. production | trial | probe | retired | generated. */
  status?: string;
  /** How the patch is applied, e.g. static-text | compile-cache | responsiveness. */
  kind?: string;
  /** Spec ids that must be applied before this one. */
  dependsOn?: string[];
  /** Spec ids this patch is known to collide with at the anchor level. */
  conflictsWith?: string[];
  /** Free-form evidence/doc pointers (paths or notes). */
  evidence?: string[];
  /** Required for retired specs: why the patch was turned off, with evidence. */
  retiredReason?: string;
  /** Required for retired specs: retirement date (YYYY-MM-DD). */
  retiredDate?: string;
  files: FileEntry[];
  /** Absolute source path, populated by the loader. */
  source?: string;
}

export interface PerSpec {
  id: string;
  files: number;
  entries: number;
  expected: number;
}

export const MAX_SPEC_FORMAT = 1;

/**
 * ADR-004 rejected variants must never re-enter a production build:
 * the cache-server family (permanently excluded), plus specs retired
 * after live breakage (atlas-parallel sprite breakage, gif-png-material
 * refuted premise, ui-compile-signature-skip HUD breakage).
 */
export const DENY_LIST: ReadonlySet<string> = new Set([
  "cache-server-v2",
  "cache-server",
  "cache-ram",
  "cache-headers",
  "cache-diagnostic",
  "server-tuning",
  "gif-png-material",
  "atlas-parallel",
  "ui-compile-signature-skip",
]);

export function isAuxSpecFile(name: string): boolean {
  return (
    name === "active.json" ||
    name === "signatures.json" ||
    name === "anchor-allowlist.json" ||
    name === "dupscan-allowlist.json"
  );
}

export class SpecError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "SpecError";
  }
}
