import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { isAbsolute, join } from "node:path";

import { applyTextReplacements, previewFind } from "../asar/text";
import { chunkMap, resolveSpecPath } from "./chunk";
import { PerSpec, Spec, SpecError } from "./types";

export interface ApplyOptions {
  /** Project/repo root used to resolve relative replace_file.source paths. */
  repoRoot: string;
  /** Optional precomputed chunk map. */
  chunks?: Map<string, string>;
  log?: (line: string) => void;
}

export interface ApplyResult {
  replacements: Map<string, Buffer>;
  patchedPaths: string[];
  perSpec: PerSpec[];
}

export function orderSpecsByDependencies(selected: readonly Spec[]): Spec[] {
  const byId = new Map(selected.map((spec) => [spec.id, spec]));
  const ordered: Spec[] = [];
  const state = new Map<string, "visiting" | "done">();
  const visit = (spec: Spec, trail: readonly string[]): void => {
    const mark = state.get(spec.id);
    if (mark === "done") {
      return;
    }
    if (mark === "visiting") {
      throw new SpecError("spec dependency cycle: " + [...trail, spec.id].join(" -> "));
    }
    state.set(spec.id, "visiting");
    for (const depId of spec.dependsOn ?? []) {
      const dep = byId.get(depId);
      if (!dep) {
        throw new SpecError(
          "[" + spec.id + "] dependsOn '" + depId + "' is not in the selected set",
        );
      }
      visit(dep, [...trail, spec.id]);
    }
    state.set(spec.id, "done");
    ordered.push(spec);
  };
  for (const spec of selected) {
    visit(spec, []);
  }
  return ordered;
}

/**
 * Apply selected specs cumulatively to stock leaf blobs. Text rules see
 * the output of earlier specs on the same leaf; replace_file reads a
 * source file whose SHA-256 must match the spec pin.
 */
export function applySpecs(
  selected: readonly Spec[],
  blobs: ReadonlyMap<string, Buffer>,
  options: ApplyOptions,
): ApplyResult {
  const log = options.log ?? (() => {});
  const replacements = new Map<string, Buffer>();
  const patchedPaths: string[] = [];
  const patchedSet = new Set<string>();
  const perSpec: PerSpec[] = [];
  let chunks = options.chunks;
  let chunkErr: Error | undefined;

  const resolvePath = (path: string): string => {
    if (path.startsWith("chunk:") && !chunks && !chunkErr) {
      try {
        chunks = chunkMap(blobs);
      } catch (err) {
        chunkErr = err as Error;
      }
    }
    if (chunkErr) {
      throw chunkErr;
    }
    return resolveSpecPath(path, blobs, chunks ?? new Map());
  };

  for (const spec of orderSpecsByDependencies(selected)) {
    let entries = 0;
    let expected = 0;
    for (const entry of spec.files) {
      const replacementsCount = entry.replacements?.length ?? 0;
      entries += replacementsCount;
      for (const rule of entry.replacements ?? []) {
        expected += rule.count ?? 1;
      }
      let path: string;
      try {
        path = resolvePath(entry.path);
      } catch (err) {
        throw new SpecError(`[${spec.id}] ${entry.path}: ${(err as Error).message}`);
      }
      if (!blobs.has(path)) {
        throw new SpecError(`[${spec.id}] path not in stock asar: ${path}`);
      }
      if (entry.replace_file) {
        const replaceFile = entry.replace_file;
        const source = isAbsolute(replaceFile.source)
          ? replaceFile.source
          : join(options.repoRoot, replaceFile.source);
        let data: Buffer;
        try {
          data = readFileSync(source);
        } catch (err) {
          throw new SpecError(
            `[${spec.id}] replace_file source not found: ${source}: ${(err as Error).message}`,
          );
        }
        const pin = replaceFile.sha256.toLowerCase();
        if (!pin) {
          throw new SpecError(`[${spec.id}] ${path}: replace_file.sha256 pin missing`);
        }
        const got = createHash("sha256").update(data).digest("hex");
        if (got !== pin) {
          throw new SpecError(
            `[${spec.id}] ${path}: sha256 mismatch for ${source}\n  expected ${pin}\n  got      ${got}`,
          );
        }
        log(
          `[${spec.id}] replace_file ${path} <- ${replaceFile.source} (${data.length} bytes, sha256 ${got.slice(0, 16)}... OK)`,
        );
        replacements.set(path, data);
      } else {
        const current = replacements.get(path) ?? blobs.get(path);
        if (!current) {
          throw new SpecError(`[${spec.id}] ${path}: missing stock blob`);
        }
        const rules = (entry.replacements ?? []).map((rule) => ({
          find: rule.find,
          replace: rule.replace,
          count: rule.count ?? 1,
        }));
        let patched: Buffer;
        try {
          patched = applyTextReplacements(current, rules);
        } catch (err) {
          throw new SpecError(`[${spec.id}] ${path}: ${(err as Error).message}`);
        }
        log(`[${spec.id}] patched ${path}: ${current.length} -> ${patched.length} bytes`);
        replacements.set(path, patched);
      }
      if (!patchedSet.has(path)) {
        patchedSet.add(path);
        patchedPaths.push(path);
      }
    }
    perSpec.push({ id: spec.id, files: spec.files.length, entries, expected });
  }
  return { replacements, patchedPaths, perSpec };
}

export function exampleFindPreview(find: string): string {
  return previewFind(find);
}
