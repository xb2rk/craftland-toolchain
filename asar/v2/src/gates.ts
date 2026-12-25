import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import type { ApplyResult } from "./apply";
import type { CatalogV2, SpecV2 } from "./types";
import type { StockIndex } from "./stock";

export interface GateProblem {
  code: string;
  message: string;
  specId?: string;
  patchId?: string;
}

export interface GateReport {
  problems: GateProblem[];
  report: Record<string, unknown>;
}

function syntaxValid(leaf: string, text: string): boolean {
  const dir = mkdtempSync(join(tmpdir(), "v2syn-"));
  const file = join(dir, leaf.split("/").pop() ?? "x.js");
  try {
    writeFileSync(file, text);
    execFileSync(process.execPath, ["--check", file], { stdio: "pipe" });
    return true;
  } catch {
    return false;
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

const PUBLISH_CHAIN_LITERALS = ["FCC_BUILD_KIND", "fcBuildMode", "GenerateEditorLib(fcMode"];

export function evaluateGates(
  catalog: CatalogV2,
  index: StockIndex,
  applyResult: ApplyResult,
  selected: readonly SpecV2[],
  options: { syntaxCheck?: boolean } = {},
): GateProblem[] {
  const problems: GateProblem[] = [];
  const dispositions = catalog.dispositions ?? [];

  for (const err of applyResult.errors) {
    const disp = dispositions.find(
      (d) => d.kind === "anchor-duplicate" && d.specId === err.specId && d.patchId === err.patchId,
    );
    if (err.code === "DUPLICATE_ANCHOR" && disp && disp.baselineId === index.baselineId) {
      continue;
    }
    if (disp && disp.baselineId !== index.baselineId) {
      problems.push({
        code: "EXPIRED_DISPOSITION",
        specId: err.specId,
        patchId: err.patchId,
        message: `[${err.specId}] disposition for patch ${err.patchId} pinned to baseline ${disp.baselineId} but stock baseline is ${index.baselineId}; disposition expired, duplicate stands: ${err.message}`,
      });
      continue;
    }
    problems.push({
      code: err.code,
      specId: err.specId,
      patchId: err.patchId,
      message: err.message,
    });
  }

  const patchedTextByLeaf = new Map<string, string>();
  for (const [leaf, buf] of applyResult.replacements) {
    patchedTextByLeaf.set(leaf, buf.toString("utf8"));
  }
  const combinedPatched = [...patchedTextByLeaf.values()].join("\n");

  if (options.syntaxCheck !== false) {
    for (const [leaf, text] of patchedTextByLeaf) {
      if (!leaf.endsWith(".js")) continue;
      if (!syntaxValid(leaf, text)) {
        problems.push({
          code: "SYNTAX",
          message: `syntax:valid failed for patched leaf ${leaf} (node --check)`,
        });
      }
    }
  }

  for (const spec of selected) {
    for (const invariant of spec.invariants ?? []) {
      if (invariant === "syntax:valid") continue; // handled above for all patched leaves
      if (invariant === "publishLabelChain") {
        const missing = PUBLISH_CHAIN_LITERALS.filter((lit) => !combinedPatched.includes(lit));
        if (missing.length > 0) {
          problems.push({
            code: "INVARIANT",
            specId: spec.id,
            message: `publishLabelChain invariant failed for ${spec.id}: missing ${missing.join(", ")} in patched leaves`,
          });
        }
        continue;
      }
      if (invariant.startsWith("assertContains:")) {
        const lit = invariant.slice("assertContains:".length);
        if (!combinedPatched.includes(lit)) {
          problems.push({
            code: "INVARIANT",
            specId: spec.id,
            message: `assertContains failed for ${spec.id}: ${lit}`,
          });
        }
        continue;
      }
      if (invariant.startsWith("assertNotContains:")) {
        const lit = invariant.slice("assertNotContains:".length);
        if (combinedPatched.includes(lit)) {
          problems.push({
            code: "INVARIANT",
            specId: spec.id,
            message: `assertNotContains failed for ${spec.id}: ${lit}`,
          });
        }
        continue;
      }
      if (invariant.startsWith("loaderDi:")) {
        const id = invariant.slice("loaderDi:".length);
        if (!combinedPatched.includes(id)) {
          problems.push({
            code: "INVARIANT",
            specId: spec.id,
            message: `loaderDi invariant failed for ${spec.id}: ${id}`,
          });
        }
        continue;
      }
      problems.push({
        code: "INVARIANT",
        specId: spec.id,
        message: `unknown invariant '${invariant}' on ${spec.id}`,
      });
    }
  }
  return problems;
}

export function buildReport(
  catalog: CatalogV2,
  index: StockIndex,
  applyResult: ApplyResult,
  problems: GateProblem[],
): Record<string, unknown> {
  return {
    baselineId: index.baselineId,
    catalogBaselineId: catalog.baselineId,
    stockSha256: index.stockSha256,
    version: index.version,
    leaves: index.leaves,
    patchedPaths: applyResult.patchedPaths,
    errors: applyResult.errors.map((e) => ({
      specId: e.specId,
      patchId: e.patchId,
      code: e.code,
      message: e.message,
      matches: (e.matches ?? []).map((m) => ({
        leaf: m.leaf,
        offset: m.offset,
        context: m.context,
      })),
    })),
    problems,
    matches: applyResult.matches.map((r) => ({
      specId: r.specId,
      patchId: r.patchId,
      leaf: r.leaf,
      offsets: r.matches.map((m) => m.offset),
    })),
  };
}
