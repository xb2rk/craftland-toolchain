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
  title: string;
  risk: string;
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

/** ADR-004 rejected variants must never re-enter a production build. */
export const DENY_LIST: ReadonlySet<string> = new Set([
  "cache-server-v2",
  "cache-server",
  "cache-ram",
  "cache-headers",
  "cache-diagnostic",
  "server-tuning",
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
