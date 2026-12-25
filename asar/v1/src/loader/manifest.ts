import {
  LOADER_CONTEXTS,
  LoaderContext,
  ManifestError,
  PatchmodManifest,
  PatchmodModuleEntry,
} from "./types";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function nonEmptyString(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "";
}

/** Normalize a manifest module file to a POSIX `modules/<name>.js` path. */
export function normalizeModuleFile(file: string): string {
  return file.replace(/\\/g, "/");
}

/** Module id used by the loader: explicit `id`, else the manifest `file`. */
export function moduleId(entry: PatchmodModuleEntry): string {
  return entry.id ?? entry.file;
}

/** Validate manifest shape at build/sync time; returns every error found. */
export function validateManifest(raw: unknown): string[] {
  const errors: string[] = [];
  if (!isRecord(raw)) {
    return ["manifest top level must be an object"];
  }
  if (typeof raw.version !== "number" || !Number.isInteger(raw.version) || raw.version < 1) {
    errors.push("manifest 'version' must be an integer >= 1");
  }
  if (raw.stockPackage !== undefined && !nonEmptyString(raw.stockPackage)) {
    errors.push("manifest 'stockPackage' must be a non-empty string when present");
  }
  if (!Array.isArray(raw.modules)) {
    errors.push("manifest 'modules' must be a list");
    return errors;
  }
  const seen = new Set<string>();
  for (let i = 0; i < raw.modules.length; i++) {
    const where = `modules[${i}]`;
    const mod = raw.modules[i];
    if (!isRecord(mod)) {
      errors.push(`${where}: must be an object`);
      continue;
    }
    if (mod.id !== undefined && !nonEmptyString(mod.id)) {
      errors.push(`${where}: 'id' must be a non-empty string when present`);
    }
    if (!nonEmptyString(mod.file)) {
      errors.push(`${where}: missing or empty 'file'`);
    } else {
      const file = normalizeModuleFile(mod.file);
      if (!file.startsWith("modules/") || file.includes("..") || !file.endsWith(".js")) {
        errors.push(`${where}: 'file' must be modules/<name>.js (got ${JSON.stringify(mod.file)})`);
      }
    }
    if (!Array.isArray(mod.contexts) || mod.contexts.length === 0) {
      errors.push(`${where}: 'contexts' must be a non-empty list`);
    } else {
      for (const ctx of mod.contexts) {
        if (typeof ctx !== "string" || !(LOADER_CONTEXTS as readonly string[]).includes(ctx)) {
          errors.push(`${where}: unknown context ${JSON.stringify(ctx)}`);
        }
      }
    }
    if (mod.options !== undefined && !isRecord(mod.options)) {
      errors.push(`${where}: 'options' must be an object when present`);
    }
    if (nonEmptyString(mod.id) || nonEmptyString(mod.file)) {
      const id = nonEmptyString(mod.id) ? mod.id : normalizeModuleFile(mod.file as string);
      if (seen.has(id)) {
        errors.push(`${where}: duplicate module id ${JSON.stringify(id)}`);
      }
      seen.add(id);
    }
  }
  return errors;
}

/** Parse and strictly validate manifest JSON; throws ManifestError. */
export function parseManifest(text: string, source: string): PatchmodManifest {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch (err) {
    throw new ManifestError(`${source}: invalid JSON: ${(err as Error).message}`);
  }
  const errors = validateManifest(raw);
  if (errors.length > 0) {
    throw new ManifestError(`${source}:\n  ${errors.join("\n  ")}`);
  }
  const doc = raw as { version: number; stockPackage?: string; modules: PatchmodModuleEntry[] };
  return {
    version: doc.version,
    ...(doc.stockPackage !== undefined ? { stockPackage: doc.stockPackage } : {}),
    modules: doc.modules.map((mod) => ({
      ...(mod.id !== undefined ? { id: mod.id } : {}),
      file: normalizeModuleFile(mod.file),
      contexts: mod.contexts,
      ...(mod.options !== undefined ? { options: mod.options } : {}),
    })),
  };
}

/** Modules that target the given runtime context, preserving manifest order. */
export function selectModules(
  manifest: PatchmodManifest,
  ctx: LoaderContext,
): PatchmodModuleEntry[] {
  return manifest.modules.filter((mod) => mod.contexts.includes(ctx));
}
