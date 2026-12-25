import { findAnchorsInText } from "./anchors";
import { resolveTarget } from "./resolve";
import type { StockIndex } from "./stock";
import type { CatalogV2, PatchV2 } from "./types";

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

function expectedCount(patch: PatchV2): number {
  if (typeof patch.expect === "object" && patch.expect !== null) return patch.expect.all;
  if (patch.expect === "exactly-one") return 1;
  return patch.count ?? 1;
}

export function diagnosePatch(
  index: StockIndex,
  specId: string,
  target: CatalogV2["specs"][number]["targets"][number],
  patch: PatchV2,
): Diagnosis {
  let leaf: string;
  try {
    leaf = resolveTarget(index, specId, target.selector);
  } catch (err) {
    const value = target.selector.value;
    const stem = value.includes(".js") ? value.replace(/\.[0-9a-f]{8}\.js$/, "") : value;
    const candidates = [...index.blobs.keys()].filter((k) => k.includes(stem.replace(/^js\//, "")));
    const status: DiagnosisStatus = candidates.length > 0 ? "PATH_MOVED" : "BROKEN";
    return {
      specId,
      patchId: patch.id,
      status,
      matches: 0,
      offsets: [],
      message: `${(err as Error).message} candidates=[${candidates.join(", ")}]`,
    };
  }
  if (patch.prependSnippet) {
    const text = index.blobs.get(leaf)!.toString("utf8");
    const anchor = patch.anchor ?? "(()=>{";
    const at = text.indexOf(anchor);
    return {
      specId,
      patchId: patch.id,
      status: at >= 0 ? "MATCH" : "ANCHOR_DRIFT",
      leaf,
      matches: at >= 0 ? 1 : 0,
      offsets: at >= 0 ? [at] : [],
      message: at >= 0 ? "prepend anchor present" : `prepend anchor missing: ${anchor}`,
    };
  }
  if (patch.replaceFile) {
    return {
      specId,
      patchId: patch.id,
      status: "MATCH",
      leaf,
      matches: 1,
      offsets: [0],
      message: "replace_file pin checked at apply time",
    };
  }
  const text = index.blobs.get(leaf)!.toString("utf8");
  const eff: PatchV2 = { ...patch, scope: patch.scope ?? target.scope };
  const found = findAnchorsInText(text, leaf, eff);
  const expected = expectedCount(patch);
  if (found.length === expected) {
    return {
      specId,
      patchId: patch.id,
      status: "MATCH",
      leaf,
      matches: found.length,
      offsets: found.map((f) => f.offset),
      message: "ok",
    };
  }
  if (found.length === 0) {
    const status: DiagnosisStatus =
      (patch.variants ?? []).length > 0 ? "CAPABILITY_CHANGED" : "ANCHOR_DRIFT";
    return {
      specId,
      patchId: patch.id,
      status,
      leaf,
      matches: 0,
      offsets: [],
      message: `expected ${expected}, got 0`,
    };
  }
  return {
    specId,
    patchId: patch.id,
    status: "BROKEN",
    leaf,
    matches: found.length,
    offsets: found.map((f) => f.offset),
    message: `expected ${expected}, got ${found.length} (duplicate/ambiguous)`,
  };
}

export function diagnose(catalog: CatalogV2, index: StockIndex): Diagnosis[] {
  const out: Diagnosis[] = [];
  for (const spec of catalog.specs) {
    for (const target of spec.targets) {
      for (const patch of target.patches) {
        out.push(diagnosePatch(index, spec.id, target, patch));
      }
    }
  }
  return out;
}
