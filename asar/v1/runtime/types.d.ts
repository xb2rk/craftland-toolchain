// Ambient contract shared by the injected loader snippets and the
// patchmod modules. Included only by tsconfig.runtime.json; never
// imported by the tooling.

interface PatchmodModuleRecord {
  id?: string;
  file: string;
  contexts: string[];
  options?: Record<string, unknown>;
}

interface PatchmodManifestDoc {
  version?: number;
  stockPackage?: string | null;
  modules?: PatchmodModuleRecord[];
}

interface PatchmodOrigConsole {
  warn: (...args: unknown[]) => unknown;
  log: (...args: unknown[]) => unknown;
  error: (...args: unknown[]) => unknown;
}

interface PatchmodApi {
  ctx: "main" | "renderer";
  loaderVersion: number;
  stockPackage: string | null;
  manifest: PatchmodManifestDoc | null;
  resourcesPath: string | null;
  localDataDir: string | null;
  modulesDir: string | null;
  fs: any;
  path: any;
  electron?: any;
  ipcRenderer?: any;
  globalThis?: typeof globalThis;
  wr?: any;
  origConsole?: PatchmodOrigConsole;
  log?(id: string, msg: string): void;
  has(id: string): boolean;
  mark(id: string): void;
  requireModule?(id: number): any;
  whenModule?(id: number, fn: (mod: any) => void, timeoutMs?: number): boolean;
  onProtocolWrap?(fn: (handler: any) => any): void;
  wrapProtocol?(handler: any): any;
}
