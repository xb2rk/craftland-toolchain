import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { parseSync } from "oxc-parser";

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

type AstNode = Record<string, unknown>;

function walkAst(root: unknown, visit: (node: AstNode) => void): void {
  const stack: unknown[] = [root];
  while (stack.length > 0) {
    const node = stack.pop() as AstNode | null;
    if (!node || typeof node !== "object") continue;
    visit(node);
    for (const value of Object.values(node)) {
      if (Array.isArray(value)) {
        for (const item of value) if (item && typeof item === "object") stack.push(item);
      } else if (value && typeof value === "object") {
        stack.push(value);
      }
    }
  }
}

function keyName(node: AstNode): string | undefined {
  const key = node["key"] as AstNode | undefined;
  return typeof key?.["name"] === "string" ? (key["name"] as string) : undefined;
}

function calleeName(node: AstNode): string | undefined {
  const callee = node["callee"] as AstNode | undefined;
  if (!callee) return undefined;
  if (callee["type"] === "Identifier") return callee["name"] as string;
  const prop = callee["property"] as AstNode | undefined;
  return typeof prop?.["name"] === "string" ? (prop["name"] as string) : undefined;
}

function subtreeHasIdentifier(root: unknown, name: string): boolean {
  let found = false;
  walkAst(root, (n) => {
    if (n["type"] === "Identifier" && n["name"] === name) found = true;
  });
  return found;
}

/**
 * AST proof that the publish label actually flows: Export(fcMode) forwards to
 * CompileForBuild(fcMode), and CompileInternal(fcMode) forwards to both
 * GenerateEditorLib(fcMode) and the CallCompiler spawn env FCC_BUILD_KIND.
 * Dead string literals elsewhere do not satisfy this.
 */
export function publishChainMissing(patchedTextByLeaf: ReadonlyMap<string, string>): string[] {
  const missing: string[] = [];
  let exportOk = false;
  let compileInternalParamsOk = false;
  let genLibOk = false;
  let envOk = false;
  for (const [leaf, text] of patchedTextByLeaf) {
    if (!leaf.endsWith(".js")) continue;
    let program: unknown;
    try {
      program = (parseSync(leaf, text, { sourceType: "script" }) as { program?: unknown }).program;
    } catch {
      continue;
    }
    walkAst(program, (node) => {
      if (node["type"] !== "MethodDefinition") return;
      const name = keyName(node);
      const fn = node["value"] as AstNode | undefined;
      const params = (fn?.["params"] ?? []) as AstNode[];
      const paramName = (p: AstNode): string => {
        if (p["type"] === "Identifier") return p["name"] as string;
        const left = p["left"] as AstNode | undefined; // AssignmentPattern default value
        return left?.["type"] === "Identifier" ? (left["name"] as string) : "";
      };
      const paramNames = params.map(paramName);
      if (name === "Export" && paramNames.includes("fcMode")) {
        walkAst(fn, (inner) => {
          if (inner["type"] === "CallExpression" && calleeName(inner) === "CompileForBuild") {
            const args = (inner["arguments"] ?? []) as unknown[];
            if (args.some((a) => subtreeHasIdentifier(a, "fcMode"))) exportOk = true;
          }
        });
      }
      if (name === "CompileInternal") {
        if (paramNames[2] === "fcMode") compileInternalParamsOk = true;
        let hasCallCompiler = false;
        let hasEnvLabel = false;
        walkAst(fn, (inner) => {
          if (inner["type"] === "CallExpression" && calleeName(inner) === "CallCompiler") {
            hasCallCompiler = true;
          }
          if (
            (inner["type"] === "Property" || inner["type"] === "PropertyDefinition") &&
            keyName(inner) === "FCC_BUILD_KIND" &&
            subtreeHasIdentifier(inner["value"], "fcMode")
          ) {
            hasEnvLabel = true;
          }
          if (inner["type"] !== "CallExpression") return;
          const callee = calleeName(inner);
          const args = (inner["arguments"] ?? []) as unknown[];
          if (
            callee === "GenerateEditorLib" &&
            args.some((a) => subtreeHasIdentifier(a, "fcMode"))
          ) {
            genLibOk = true;
          }
        });
        // The env object is built in a local (`_={...env:{FCC_BUILD_KIND:fcMode}}`)
        // and passed to CallCompiler(s,h,_,...): require both the labelled
        // property and the CallCompiler call inside this same method.
        if (hasCallCompiler && hasEnvLabel) envOk = true;
      }
    });
  }
  if (!exportOk) missing.push("Export(fcMode)->CompileForBuild(fcMode)");
  if (!compileInternalParamsOk) missing.push("CompileInternal third parameter fcMode");
  if (!genLibOk) missing.push("GenerateEditorLib(fcMode) call inside CompileInternal");
  if (!envOk)
    missing.push("FCC_BUILD_KIND:fcMode in CallCompiler spawn env inside CompileInternal");
  return missing;
}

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

  // Dupscan-lite: an exact literal find that also occurs verbatim in another
  // JS leaf which no sharing patch covers is a duplicate candidate. It is a
  // problem unless a baseline-matched `dupscan` disposition names the leaf.
  {
    const patchDef = new Map<
      string,
      { find?: string; template?: string; variants?: Array<{ find?: string }> }
    >();
    for (const spec of selected) {
      for (const target of spec.targets) {
        for (const patch of target.patches) {
          patchDef.set(`${spec.id}#${patch.id}`, patch);
        }
      }
    }
    const covered = new Set<string>(); // `${find}\0${leaf}` patched by a record with that find
    const literalFindsOf = (specId: string, patchId: string): string[] => {
      const def = patchDef.get(`${specId}#${patchId}`);
      if (!def) return [];
      if (def.template) return [];
      return [def.find, ...(def.variants ?? []).map((v) => v.find)].filter(
        (f): f is string => typeof f === "string" && f.length > 0,
      );
    };
    for (const record of applyResult.matches) {
      for (const f of literalFindsOf(record.specId, record.patchId)) {
        covered.add(`${f}\0${record.leaf}`);
      }
    }
    const seenProblem = new Set<string>();
    const jsLeaves = [...index.blobs.keys()]
      .filter((k) => k.endsWith(".js") && !k.startsWith("node_modules/"))
      .sort();
    const stockText = new Map(jsLeaves.map((l) => [l, index.blobs.get(l)!.toString("utf8")]));
    for (const record of applyResult.matches) {
      for (const f of literalFindsOf(record.specId, record.patchId)) {
        for (const candidate of jsLeaves) {
          if (candidate === record.leaf) continue;
          if (!stockText.get(candidate)!.includes(f)) continue;
          if (covered.has(`${f}\0${candidate}`)) continue;
          const key = `${record.specId}#${record.patchId}#${candidate}`;
          if (seenProblem.has(key)) continue;
          seenProblem.add(key);
          const disp = dispositions.find(
            (d) =>
              d.kind === "dupscan" &&
              d.baselineId === index.baselineId &&
              d.specId === record.specId &&
              d.patchId === record.patchId &&
              d.leaf === candidate,
          );
          if (disp) continue;
          problems.push({
            code: "DUPLICATE_CANDIDATE",
            specId: record.specId,
            patchId: record.patchId,
            message: `[${record.specId}] patch ${record.patchId} find also occurs in unpatched leaf ${candidate} (dupscan-lite); add a baseline-scoped dupscan disposition or patch/cover that leaf`,
          });
        }
      }
    }
  }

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
        const missing = publishChainMissing(patchedTextByLeaf);
        if (missing.length > 0) {
          problems.push({
            code: "INVARIANT",
            specId: spec.id,
            message: `publishLabelChain invariant failed for ${spec.id} (AST proof): missing ${missing.join(", ")}`,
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
