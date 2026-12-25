import { existsSync, readdirSync, readFileSync } from "node:fs";
import { basename, join } from "node:path";

import { z } from "zod";

import type { CatalogV2 } from "./types";

const scopeSchema = z
  .object({
    moduleId: z.number().int().optional(),
    method: z.string().min(1).optional(),
    property: z.string().min(1).optional(),
    afterMarker: z.string().min(1).optional(),
    beforeMarker: z.string().min(1).optional(),
  })
  .strict();

const variantSchema = z
  .object({
    when: z.string().min(1),
    find: z.string().min(1).optional(),
    template: z.string().min(1).optional(),
    replace: z.string().optional(),
    scope: scopeSchema.optional(),
  })
  .strict();

const patchSchema = z
  .object({
    id: z.string().min(1),
    find: z.string().min(1).optional(),
    template: z.string().min(1).optional(),
    replace: z.string().optional(),
    count: z.number().int().min(1).optional(),
    expect: z
      .union([z.literal("exactly-one"), z.object({ all: z.number().int().min(1) }).strict()])
      .optional(),
    scope: scopeSchema.optional(),
    variants: z.array(variantSchema).optional(),
    prependSnippet: z.string().min(1).optional(),
    anchor: z.string().min(1).optional(),
    replaceFile: z
      .object({ source: z.string().min(1), sha256: z.string().regex(/^[0-9a-f]{64}$/i) })
      .strict()
      .optional(),
  })
  .strict()
  .refine(
    (p) =>
      Boolean(p.prependSnippet) ||
      Boolean(p.replaceFile) ||
      ((Boolean(p.find) || Boolean(p.template)) &&
        (p.replace !== undefined || (p.variants ?? []).some((v) => v.replace !== undefined))),
    { message: "patch needs one of prependSnippet / replaceFile / (find|template)+replace" },
  );

const targetSchema = z
  .object({
    id: z.string().min(1).optional(),
    selector: z
      .object({
        kind: z.enum(["entry", "chunk", "symbol", "literal", "module", "leafPrefix"]),
        value: z.string().min(1),
      })
      .strict(),
    scope: scopeSchema.optional(),
    patches: z.array(patchSchema).min(1),
  })
  .strict();

export const specSchema = z
  .object({
    id: z.string().min(1),
    title: z.string().min(1),
    description: z.string().optional(),
    risk: z.enum(["low", "medium", "high"]),
    status: z.enum(["production", "trial", "probe", "retired"]),
    dependsOn: z.array(z.string().min(1)).optional(),
    conflictsWith: z.array(z.string().min(1)).optional(),
    retiredReason: z.string().min(1).optional(),
    retiredDate: z
      .string()
      .regex(/^\d{4}-\d{2}-\d{2}$/)
      .optional(),
    targets: z.array(targetSchema).min(1),
    invariants: z.array(z.string().min(1)).optional(),
  })
  .strict()
  .superRefine((spec, ctx) => {
    if (spec.status === "retired") {
      if (!spec.retiredReason) {
        ctx.addIssue({
          code: "custom",
          path: ["retiredReason"],
          message: `${spec.id}: retired spec must carry 'retiredReason'`,
        });
      }
      if (!spec.retiredDate) {
        ctx.addIssue({
          code: "custom",
          path: ["retiredDate"],
          message: `${spec.id}: retired spec must carry 'retiredDate'`,
        });
      }
    }
  });

export const dispositionSchema = z
  .object({
    baselineId: z.string().min(1),
    kind: z.string().min(1),
    specId: z.string().min(1).optional(),
    patchId: z.string().min(1).optional(),
    leaf: z.string().min(1).optional(),
    reason: z.string().optional(),
  })
  .strict();

/** On-disk index (`catalog/catalog.json`): identity + selection only. */
export const catalogIndexSchema = z
  .object({
    schemaVersion: z.literal(2),
    baselineId: z.string().min(1),
    selection: z.array(z.string().min(1)),
    denyList: z.array(z.string().min(1)),
  })
  .strict();

export const dispositionsFileSchema = z
  .object({ dispositions: z.array(dispositionSchema).default([]) })
  .strict();

export const catalogSchema = z
  .object({
    schemaVersion: z.literal(2),
    baselineId: z.string().min(1),
    selection: z.array(z.string().min(1)),
    denyList: z.array(z.string().min(1)),
    specs: z.array(specSchema).min(1),
    dispositions: z.array(dispositionSchema).default([]),
  })
  .strict()
  .superRefine((catalog, ctx) => {
    const ids = new Set(catalog.specs.map((s) => s.id));
    const selected = new Set<string>();
    for (const id of catalog.selection) {
      if (selected.has(id)) {
        ctx.addIssue({ code: "custom", message: `selection: duplicate id '${id}'` });
      }
      selected.add(id);
      if (!ids.has(id)) {
        ctx.addIssue({ code: "custom", message: `selection: unknown spec id '${id}'` });
      }
    }
    if (ids.has("publish-route") && !selected.has("publish-route")) {
      ctx.addIssue({
        code: "custom",
        message:
          "selection: catalog contains 'publish-route' but selection does not include it; Studio Build/Publish would reach the compiler wrapper unlabeled",
      });
    }
    for (const spec of catalog.specs) {
      if (!selected.has(spec.id)) continue;
      for (const dep of spec.dependsOn ?? []) {
        if (!selected.has(dep)) {
          ctx.addIssue({
            code: "custom",
            message: `selection: spec '${spec.id}' dependsOn '${dep}' is not in the active selection`,
          });
        }
      }
    }
  });

export function validateCatalog(raw: unknown): string[] {
  const result = catalogSchema.safeParse(raw);
  if (result.success) return [];
  return result.error.issues.map((i) => `${i.path.join(".")}: ${i.message}`);
}

export function parseCatalog(raw: unknown): CatalogV2 {
  const result = catalogSchema.safeParse(raw);
  if (!result.success) {
    throw new Error(`invalid catalog: ${validateCatalog(raw).join("\n")}`);
  }
  return result.data as CatalogV2;
}

function readJsonFile(path: string): { value?: unknown; error?: string } {
  try {
    return { value: JSON.parse(readFileSync(path, "utf8")) as unknown };
  } catch (err) {
    return { error: `${path}: ${(err as Error).message}` };
  }
}

function formatIssues(
  prefix: string,
  issues: Array<{ path: readonly PropertyKey[]; message: string }>,
): string[] {
  return issues.map((i) => {
    const p = i.path.map((seg) => String(seg)).join(".");
    return `${prefix}${p ? `${p}: ` : ""}${i.message}`;
  });
}

/**
 * Assemble a catalog directory into one CatalogV2:
 *   catalog.json        index (schemaVersion, baselineId, selection, denyList)
 *   dispositions.json   optional { dispositions: [...] }
 *   specs/<id>.spec.json one file per spec; filename must equal `<id>.spec.json`
 * File-level errors are collected with filenames; cross-field rules run
 * through the full catalog schema once every file is individually valid.
 */
export function assembleCatalog(dir: string): { catalog?: CatalogV2; errors: string[] } {
  const errors: string[] = [];
  const indexPath = join(dir, "catalog.json");
  const indexRead = readJsonFile(indexPath);
  if (indexRead.error) return { errors: [indexRead.error] };
  const indexResult = catalogIndexSchema.safeParse(indexRead.value);
  if (!indexResult.success) {
    return { errors: formatIssues(`${indexPath}: `, indexResult.error.issues) };
  }
  const index = indexResult.data;

  let dispositions: CatalogV2["dispositions"] = [];
  const dispPath = join(dir, "dispositions.json");
  if (existsSync(dispPath)) {
    const read = readJsonFile(dispPath);
    if (read.error) errors.push(read.error);
    else {
      const parsed = dispositionsFileSchema.safeParse(read.value);
      if (!parsed.success) errors.push(...formatIssues(`${dispPath}: `, parsed.error.issues));
      else dispositions = parsed.data.dispositions as CatalogV2["dispositions"];
    }
  }

  const specsDir = join(dir, "specs");
  const specs: CatalogV2["specs"] = [];
  const seenIds = new Map<string, string>();
  let entries: string[] = [];
  try {
    entries = readdirSync(specsDir)
      .filter((name) => name.endsWith(".spec.json"))
      .sort();
  } catch (err) {
    errors.push(`${specsDir}: ${(err as Error).message}`);
  }
  if (entries.length === 0 && errors.length === 0) {
    errors.push(`${specsDir}: no *.spec.json spec files found`);
  }
  for (const name of entries) {
    const path = join(specsDir, name);
    const read = readJsonFile(path);
    if (read.error) {
      errors.push(read.error);
      continue;
    }
    const parsed = specSchema.safeParse(read.value);
    if (!parsed.success) {
      errors.push(...formatIssues(`${path}: `, parsed.error.issues));
      continue;
    }
    const spec = parsed.data as CatalogV2["specs"][number];
    const expectedName = `${spec.id}.spec.json`;
    if (basename(path) !== expectedName) {
      errors.push(`${path}: file name must be '${expectedName}' to match spec id '${spec.id}'`);
      continue;
    }
    const previous = seenIds.get(spec.id);
    if (previous) {
      errors.push(`duplicate spec id '${spec.id}' in ${previous} and ${path}`);
      continue;
    }
    seenIds.set(spec.id, path);
    specs.push(spec);
  }
  if (errors.length > 0) return { errors };

  const assembled: CatalogV2 = {
    schemaVersion: 2,
    baselineId: index.baselineId,
    selection: index.selection,
    denyList: index.denyList,
    specs,
    dispositions,
  };
  const crossErrors = validateCatalog(assembled);
  if (crossErrors.length > 0) return { errors: crossErrors };
  return { catalog: assembled, errors: [] };
}

export function validateCatalogDir(dir: string): string[] {
  return assembleCatalog(dir).errors;
}

export function loadCatalog(dir: string): CatalogV2 {
  const { catalog, errors } = assembleCatalog(dir);
  if (!catalog) {
    throw new Error(`invalid catalog in ${dir}:\n${errors.join("\n")}`);
  }
  return catalog;
}

export function selectActive(
  catalog: CatalogV2,
  ids?: readonly string[],
): { selected: CatalogV2["specs"]; skipped: string[] } {
  const wanted = ids && ids.length > 0 ? [...ids] : [...catalog.selection];
  const byId = new Map(catalog.specs.map((s) => [s.id, s]));
  const deny = new Set(catalog.denyList);
  const seen = new Set<string>();
  const selected: CatalogV2["specs"] = [];
  for (const id of wanted) {
    if (seen.has(id)) throw new Error(`selection: duplicate id '${id}'`);
    seen.add(id);
    if (deny.has(id)) throw new Error(`selection: spec '${id}' is deny-listed`);
    const spec = byId.get(id);
    if (!spec) throw new Error(`selection: unknown spec id '${id}'`);
    selected.push(spec);
  }
  for (const spec of selected) {
    for (const dep of spec.dependsOn ?? []) {
      if (!seen.has(dep)) {
        throw new Error(`selection: spec '${spec.id}' dependsOn '${dep}' is not selected`);
      }
    }
  }
  return { selected, skipped: catalog.specs.map((s) => s.id).filter((id) => !seen.has(id)) };
}
