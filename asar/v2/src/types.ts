export type SelectorKind = "entry" | "chunk" | "symbol" | "literal" | "module" | "leafPrefix";

export interface ScopeV2 {
  moduleId?: number;
  method?: string;
  property?: string;
  afterMarker?: string;
  beforeMarker?: string;
}

export interface VariantV2 {
  /** Capability probe: literal marker that must appear in the leaf text. */
  when: string;
  find?: string;
  template?: string;
  replace?: string;
  scope?: ScopeV2;
}

export interface PatchV2 {
  id: string;
  find?: string;
  template?: string;
  replace?: string;
  count?: number;
  expect?: "exactly-one" | { all: number };
  scope?: ScopeV2;
  variants?: VariantV2[];
  prependSnippet?: string;
  anchor?: string;
  replaceFile?: { source: string; sha256: string };
}

export interface TargetV2 {
  id?: string;
  selector: { kind: SelectorKind; value: string };
  scope?: ScopeV2;
  patches: PatchV2[];
}

export type Risk = "low" | "medium" | "high";
export type SpecStatus = "production" | "trial" | "probe" | "retired";

export interface SpecV2 {
  id: string;
  title: string;
  description?: string;
  risk: Risk;
  status: SpecStatus;
  dependsOn?: string[];
  conflictsWith?: string[];
  retiredReason?: string;
  retiredDate?: string;
  targets: TargetV2[];
  invariants?: string[];
}

export interface Disposition {
  baselineId: string;
  kind: string;
  specId?: string;
  patchId?: string;
  leaf?: string;
  reason?: string;
}

export interface CatalogV2 {
  schemaVersion: 2;
  baselineId: string;
  selection: string[];
  denyList: string[];
  specs: SpecV2[];
  dispositions: Disposition[];
}
