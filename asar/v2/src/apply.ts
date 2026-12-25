import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { isAbsolute, join } from "node:path";

import MagicString from "magic-string";

import { findAnchorsInText, renderTemplate, type AnchorMatch } from "./anchors";
import { resolveTarget } from "./resolve";
import type { StockIndex } from "./stock";
import type { PatchV2, SpecV2 } from "./types";

export interface ApplyError {
  specId: string;
  patchId: string;
  code:
    | "ANCHOR_MISS"
    | "DUPLICATE_ANCHOR"
    | "RESOLVE_ERROR"
    | "REPLACE_FILE_SHA_MISMATCH"
    | "EXPECT_MISMATCH"
    | "AMBIGUOUS_VARIANT";
  message: string;
  matches?: AnchorMatch[];
}

export interface PatchMatchRecord {
  specId: string;
  patchId: string;
  leaf: string;
  matches: AnchorMatch[];
}

export interface ApplyResult {
  replacements: Map<string, Buffer>;
  patchedPaths: string[];
  errors: ApplyError[];
  matches: PatchMatchRecord[];
}

export interface ApplyOptions {
  repoRoot?: string;
  runtimeDir?: string;
  log?: (line: string) => void;
}

export function orderSpecs(selected: readonly SpecV2[]): SpecV2[] {
  const byId = new Map(selected.map((s) => [s.id, s]));
  const ordered: SpecV2[] = [];
  const state = new Map<string, "visiting" | "done">();
  const visit = (spec: SpecV2, trail: readonly string[]): void => {
    const mark = state.get(spec.id);
    if (mark === "done") return;
    if (mark === "visiting") {
      throw new Error(`spec dependency cycle: ${[...trail, spec.id].join(" -> ")}`);
    }
    state.set(spec.id, "visiting");
    for (const dep of spec.dependsOn ?? []) {
      const depSpec = byId.get(dep);
      if (!depSpec) throw new Error(`[${spec.id}] dependsOn '${dep}' is not in the selected set`);
      visit(depSpec, [...trail, spec.id]);
    }
    state.set(spec.id, "done");
    ordered.push(spec);
  };
  for (const spec of selected) visit(spec, []);
  return ordered;
}

function effectivePatch(patch: PatchV2, text: string): PatchV2 {
  for (const variant of patch.variants ?? []) {
    if (text.includes(variant.when)) {
      return {
        ...patch,
        find: variant.find ?? patch.find,
        template: variant.template ?? patch.template,
        replace: variant.replace ?? patch.replace,
        scope: variant.scope ?? patch.scope,
      };
    }
  }
  return patch;
}

export function applyCatalog(
  index: StockIndex,
  selected: readonly SpecV2[],
  options: ApplyOptions = {},
): ApplyResult {
  const log = options.log ?? (() => {});
  const repoRoot = options.repoRoot ?? process.cwd();
  const replacements = new Map<string, Buffer>();
  const patchedPaths: string[] = [];
  const patchedSet = new Set<string>();
  const errors: ApplyError[] = [];
  const matches: PatchMatchRecord[] = [];

  const currentText = (leaf: string): string =>
    (replacements.get(leaf) ?? index.blobs.get(leaf))!.toString("utf8");
  const markPatched = (leaf: string): void => {
    if (!patchedSet.has(leaf)) {
      patchedSet.add(leaf);
      patchedPaths.push(leaf);
    }
  };

  for (const spec of orderSpecs(selected)) {
    for (const target of spec.targets) {
      let leaf: string;
      try {
        leaf = resolveTarget(index, spec.id, target.selector);
      } catch (err) {
        for (const patch of target.patches) {
          errors.push({
            specId: spec.id,
            patchId: patch.id,
            code: "RESOLVE_ERROR",
            message: (err as Error).message,
          });
        }
        continue;
      }
      for (const rawPatch of target.patches) {
        const patch: PatchV2 = {
          ...rawPatch,
          scope: rawPatch.scope ?? target.scope,
        };
        if (patch.replaceFile) {
          const source = isAbsolute(patch.replaceFile.source)
            ? patch.replaceFile.source
            : join(repoRoot, patch.replaceFile.source);
          let data: Buffer;
          try {
            data = readFileSync(source);
          } catch (err) {
            errors.push({
              specId: spec.id,
              patchId: patch.id,
              code: "REPLACE_FILE_SHA_MISMATCH",
              message: `[${spec.id}] replace_file source not found: ${source}: ${(err as Error).message}`,
            });
            continue;
          }
          const got = createHash("sha256").update(data).digest("hex");
          if (got !== patch.replaceFile.sha256.toLowerCase()) {
            errors.push({
              specId: spec.id,
              patchId: patch.id,
              code: "REPLACE_FILE_SHA_MISMATCH",
              message: `[${spec.id}] ${leaf}: sha256 mismatch expected ${patch.replaceFile.sha256} got ${got}`,
            });
            continue;
          }
          replacements.set(leaf, data);
          markPatched(leaf);
          matches.push({ specId: spec.id, patchId: patch.id, leaf, matches: [] });
          continue;
        }
        if (patch.prependSnippet) {
          const text = currentText(leaf);
          const anchor = patch.anchor ?? "(()=>{";
          const at = text.indexOf(anchor);
          if (at < 0) {
            errors.push({
              specId: spec.id,
              patchId: patch.id,
              code: "ANCHOR_MISS",
              message: `[${spec.id}] ${leaf}: prepend anchor not found: ${anchor}`,
            });
            continue;
          }
          const runtimeDir = options.runtimeDir ?? join(repoRoot, "runtime");
          let snippet: string;
          try {
            snippet = readFileSync(
              join(runtimeDir, ...patch.prependSnippet.split("/")),
              "utf8",
            ).trim();
          } catch (err) {
            errors.push({
              specId: spec.id,
              patchId: patch.id,
              code: "ANCHOR_MISS",
              message: `[${spec.id}] snippet not found: ${patch.prependSnippet}: ${(err as Error).message}`,
            });
            continue;
          }
          const ms = new MagicString(text);
          ms.prependLeft(at, `${snippet};`);
          replacements.set(leaf, Buffer.from(ms.toString(), "utf8"));
          markPatched(leaf);
          const m: AnchorMatch = {
            leaf,
            offset: at,
            end: at,
            context: text.slice(Math.max(0, at - 60), at + 60),
            captures: {},
          };
          matches.push({ specId: spec.id, patchId: patch.id, leaf, matches: [m] });
          log(`[${spec.id}] prepend ${patch.prependSnippet} @ ${leaf}:${at}`);
          continue;
        }
        const text = currentText(leaf);
        // Fail closed when both a variant signature and the base signature are
        // present: first-substring-wins must never silently pick a site.
        const chosenVariant = (patch.variants ?? []).find((v) => text.includes(v.when));
        if (
          chosenVariant &&
          patch.find &&
          chosenVariant.find &&
          chosenVariant.find !== patch.find &&
          text.includes(patch.find) &&
          text.includes(chosenVariant.find)
        ) {
          errors.push({
            specId: spec.id,
            patchId: patch.id,
            code: "AMBIGUOUS_VARIANT",
            message: `[${spec.id}] ${leaf}: both base and variant signatures present for patch ${patch.id}; refusing to guess which site to patch`,
          });
          matches.push({ specId: spec.id, patchId: patch.id, leaf, matches: [] });
          continue;
        }
        const eff = effectivePatch(patch, text);
        const found = findAnchorsInText(text, leaf, eff);
        matches.push({ specId: spec.id, patchId: patch.id, leaf, matches: found });
        const expected =
          typeof eff.expect === "object" && eff.expect !== null
            ? eff.expect.all
            : eff.expect === "exactly-one" || (eff.expect === undefined && eff.count === undefined)
              ? 1
              : eff.count;
        if (found.length !== expected) {
          const code =
            found.length === 0
              ? "ANCHOR_MISS"
              : found.length > 1 && expected === 1
                ? "DUPLICATE_ANCHOR"
                : "EXPECT_MISMATCH";
          errors.push({
            specId: spec.id,
            patchId: patch.id,
            code,
            message:
              code === "DUPLICATE_ANCHOR"
                ? `[${spec.id}] ${leaf}: DUPLICATE_ANCHOR ${found.length} sites at offsets ${found.map((f) => f.offset).join(", ")}`
                : `[${spec.id}] ${leaf}: expected ${expected} occurrence(s), got ${found.length} for patch ${patch.id}`,
            matches: found,
          });
          continue;
        }
        const ms = new MagicString(text);
        const sorted = [...found].sort((a, b) => b.offset - a.offset);
        for (const m of sorted) {
          ms.overwrite(m.offset, m.end, renderTemplate(eff.replace ?? "", m.captures));
        }
        replacements.set(leaf, Buffer.from(ms.toString(), "utf8"));
        markPatched(leaf);
      }
    }
  }
  return { replacements, patchedPaths, errors, matches };
}
