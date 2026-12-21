export type LoaderContext = "main" | "renderer";

export const LOADER_CONTEXTS: readonly LoaderContext[] = ["main", "renderer"];

export interface PatchmodModuleEntry {
  id?: string;
  file: string;
  contexts: LoaderContext[];
  options?: Record<string, unknown>;
}

export interface PatchmodManifest {
  version: number;
  stockPackage?: string;
  modules: PatchmodModuleEntry[];
}

export class ManifestError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ManifestError";
  }
}
