import {
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { basename, join } from "node:path";

import { activeSelection, idsOf, loadSpecs, selectActive, selectSpecs } from "./load";
import { SpecError } from "./types";

function jsonFiles(dir: string): string[] {
  if (!existsSync(dir)) {
    return [];
  }
  return readdirSync(dir, { withFileTypes: true })
    .filter((entry) => entry.isFile() && entry.name.endsWith(".json"))
    .map((entry) => entry.name)
    .sort();
}

function copyCatalogFile(src: string, dst: string): void {
  if (existsSync(dst)) {
    const a = readFileSync(src);
    const b = readFileSync(dst);
    if (a.equals(b)) {
      return;
    }
    throw new SpecError(
      `catalog file ${basename(src)} collides with a staged file of the same name (${dst})`,
    );
  }
  writeFileSync(dst, readFileSync(src));
}

/**
 * Stage the full spec catalog into `outDir`: every root *.json (specs,
 * aux data, active.json, generated loader.spec.json) plus trials/*.json.
 * Selection is not decided here; active.json travels with the catalog.
 */
export function stageCombined(specsDir: string, outDir: string): string {
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });
  for (const name of jsonFiles(specsDir)) {
    writeFileSync(join(outDir, name), readFileSync(join(specsDir, name)));
  }
  for (const name of jsonFiles(join(specsDir, "trials"))) {
    copyCatalogFile(join(specsDir, "trials", name), join(outDir, name));
  }
  validateCatalog(outDir);
  return outDir;
}

/**
 * Stage production specs plus every trial spec without active.json so
 * a trial build selects the whole catalog. Root specs come from
 * `prodStaging` (already staged).
 */
export function stageTrial(specsDir: string, prodStaging: string, outDir: string): string {
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });
  for (const name of jsonFiles(prodStaging)) {
    if (name === "active.json") {
      continue;
    }
    writeFileSync(join(outDir, name), readFileSync(join(prodStaging, name)));
  }
  for (const name of jsonFiles(join(specsDir, "trials"))) {
    const dst = join(outDir, name);
    if (existsSync(dst)) {
      const a = readFileSync(join(specsDir, "trials", name));
      const b = readFileSync(dst);
      if (a.equals(b)) {
        continue;
      }
      throw new SpecError(`trial spec ${name} collides with a production spec of the same name`);
    }
    writeFileSync(dst, readFileSync(join(specsDir, "trials", name)));
  }
  return outDir;
}

/** Validate a staged catalog: loader present/loadable and active ids resolve. */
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
}

/** Ids a production build from `dir` would apply, in apply order. */
export function selectedIds(dir: string): string[] {
  const all = loadSpecs(dir);
  const active = activeSelection(dir);
  const { selected } = active.present
    ? selectActive(all, active.ids)
    : selectSpecs(all);
  return idsOf(selected);
}
