import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { basename, join, relative, sep } from "node:path";

import {
  activeSelection,
  idsOf,
  loadSpecs,
  selectActive,
  selectSpecs,
  validateActiveSelection,
} from "./load";
import { SpecError } from "./types";

interface JsonFileRef {
  rel: string;
  name: string;
  full: string;
}

function collectJsonFiles(rootDir: string, current: string, out: JsonFileRef[]): void {
  let entries;
  try {
    entries = readdirSync(current, { withFileTypes: true });
  } catch {
    return;
  }
  for (const entry of [...entries].sort((a, b) => a.name.localeCompare(b.name))) {
    const full = join(current, entry.name);
    if (entry.isDirectory()) {
      collectJsonFiles(rootDir, full, out);
    } else if (entry.isFile() && entry.name.endsWith(".json")) {
      out.push({
        rel: relative(rootDir, full).split(sep).join("/"),
        name: entry.name,
        full,
      });
    }
  }
}

function catalogJsonFiles(specsDir: string, includeRetired: boolean): JsonFileRef[] {
  const out: JsonFileRef[] = [];
  collectJsonFiles(specsDir, specsDir, out);
  return out.filter(
    (file) => includeRetired || !(file.rel === "retired" || file.rel.startsWith("retired/")),
  );
}

function copyFlattened(files: readonly JsonFileRef[], outDir: string): void {
  for (const file of files) {
    const dst = join(outDir, file.name);
    if (existsSync(dst)) {
      const a = readFileSync(file.full);
      const b = readFileSync(dst);
      if (a.equals(b)) {
        continue;
      }
      throw new SpecError(
        `catalog file ${file.name} collides with a staged file of the same name (${file.rel} -> ${dst})`,
      );
    }
    writeFileSync(dst, readFileSync(file.full));
  }
}

export function stageCombined(specsDir: string, outDir: string): string {
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });
  copyFlattened(catalogJsonFiles(specsDir, false), outDir);
  validateCatalog(outDir);
  return outDir;
}

export function stageTrial(specsDir: string, prodStaging: string, outDir: string): string {
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });
  const flat: JsonFileRef[] = [];
  collectJsonFiles(prodStaging, prodStaging, flat);
  copyFlattened(
    flat.filter((file) => file.name !== "active.json"),
    outDir,
  );
  const trialsRoot = join(specsDir, "trials");
  const trialFiles: JsonFileRef[] = [];
  collectJsonFiles(trialsRoot, trialsRoot, trialFiles);
  copyFlattened(trialFiles, outDir);
  return outDir;
}

export function validateCatalog(staging: string): void {
  const loaderStaged = join(staging, "loader.spec.json");
  if (!existsSync(loaderStaged)) {
    throw new SpecError(`catalog validation: loader spec missing in staging: ${loaderStaged}`);
  }
  const all = loadSpecs(staging);
  if (!all.some((spec) => spec.source && basename(spec.source) === "loader.spec.json")) {
    throw new SpecError(
      `catalog validation: loader spec (loader.spec.json) not loadable from staging ${staging}`,
    );
  }
  const active = activeSelection(staging);
  if (!active.present) {
    return;
  }
  selectActive(all, active.ids);
  const activeErrors = validateActiveSelection(staging, all);
  if (activeErrors.length > 0) {
    throw new SpecError(`catalog validation: ${activeErrors.join("\n")}`);
  }
}

export function selectedIds(dir: string): string[] {
  const all = loadSpecs(dir);
  const active = activeSelection(dir);
  const { selected } = active.present ? selectActive(all, active.ids) : selectSpecs(all);
  return idsOf(selected);
}
