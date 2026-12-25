import { applyCatalog, type ApplyOptions } from "./apply";
import type { StockIndex } from "./stock";
import type { CatalogV2 } from "./types";

export type DiagnosisStatus =
  "MATCH" | "PATH_MOVED" | "ANCHOR_DRIFT" | "CAPABILITY_CHANGED" | "BROKEN";

export interface Diagnosis {
  specId: string;
  patchId: string;
  status: DiagnosisStatus;
  leaf?: string;
  matches: number;
  offsets: number[];
  message: string;
}

/**
 * Diagnose by actually applying the catalog cumulatively to the stock:
 * variant selection, chained patches and dependency order all behave
 * exactly as in a real build, so a patch is MATCH only if the build
 * would apply it.
 */
export function diagnose(
  catalog: CatalogV2,
  index: StockIndex,
  options: ApplyOptions = {},
): Diagnosis[] {
  const byId = new Map(catalog.specs.map((s) => [s.id, s]));
  const selected = catalog.selection
    .map((id) => byId.get(id))
    .filter((s): s is NonNullable<typeof s> => Boolean(s));
  const result = applyCatalog(index, selected, options);
  const matchByKey = new Map(result.matches.map((m) => [`${m.specId}#${m.patchId}`, m]));
  const errorByKey = new Map(result.errors.map((e) => [`${e.specId}#${e.patchId}`, e]));

  const out: Diagnosis[] = [];
  for (const spec of selected) {
    for (const target of spec.targets) {
      for (const patch of target.patches) {
        const key = `${spec.id}#${patch.id}`;
        const record = matchByKey.get(key);
        const err = errorByKey.get(key);
        if (!err) {
          out.push({
            specId: spec.id,
            patchId: patch.id,
            status: "MATCH",
            leaf: record?.leaf,
            matches: record?.matches.length ?? 0,
            offsets: (record?.matches ?? []).map((m) => m.offset),
            message: "ok",
          });
          continue;
        }
        let status: DiagnosisStatus;
        if (err.code === "RESOLVE_ERROR") {
          status = err.message.includes("(none)") ? "BROKEN" : "PATH_MOVED";
        } else if (err.code === "ANCHOR_MISS") {
          // Neither base nor any variant matched on the cumulative text:
          // that is drift, not a silent capability change.
          status = "ANCHOR_DRIFT";
        } else {
          status = "BROKEN";
        }
        out.push({
          specId: spec.id,
          patchId: patch.id,
          status,
          leaf: record?.leaf,
          matches: record?.matches.length ?? err.matches?.length ?? 0,
          offsets: (err.matches ?? record?.matches ?? []).map((m) => m.offset),
          message: err.message,
        });
      }
    }
  }
  return out;
}

export interface RebaseChange {
  specId: string;
  patchId: string;
  status: DiagnosisStatus;
  leaf?: string;
  selector?: { kind: string; value: string };
  message: string;
}

export function rebaseDiff(
  catalog: CatalogV2,
  results: readonly Diagnosis[],
): { changes: RebaseChange[] } {
  const selectorByKey = new Map<string, { kind: string; value: string }>();
  for (const spec of catalog.specs) {
    for (const target of spec.targets) {
      for (const patch of target.patches) {
        selectorByKey.set(`${spec.id}#${patch.id}`, target.selector);
      }
    }
  }
  return {
    changes: results
      .filter((d) => d.status !== "MATCH")
      .map((d) => ({
        specId: d.specId,
        patchId: d.patchId,
        status: d.status,
        leaf: d.leaf,
        selector: selectorByKey.get(`${d.specId}#${d.patchId}`),
        message: d.message,
      })),
  };
}
