import { parseSync } from "oxc-parser";

import type { StockIndex } from "./stock";
import type { PatchV2, ScopeV2 } from "./types";

export interface AnchorMatch {
  leaf: string;
  offset: number;
  end: number;
  context: string;
  captures: Record<string, string>;
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

const CAPTURE_KEYWORDS = new Set([
  "this",
  "return",
  "const",
  "let",
  "var",
  "new",
  "typeof",
  "void",
  "if",
  "else",
  "for",
  "while",
  "function",
  "class",
  "await",
  "async",
  "yield",
  "delete",
  "in",
  "of",
  "instanceof",
  "switch",
  "case",
  "break",
  "continue",
  "try",
  "catch",
  "finally",
  "throw",
  "null",
  "true",
  "false",
  "undefined",
]);

export function templateToRegex(template: string): { regex: RegExp; names: string[] } {
  const names: string[] = [];
  let pattern = "";
  let last = 0;
  const re = /\$([vx])(\d+)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(template)) !== null) {
    pattern += escapeRegExp(template.slice(last, m.index));
    const name = `${m[1]}${m[2]}`;
    if (!names.includes(name)) {
      names.push(name);
      // $v = identifier capture; $x = word-token capture (e.g. CSS data-v hash).
      pattern +=
        m[1] === "v"
          ? `(?<${name}>[A-Za-z_$][A-Za-z0-9_$]*)`
          : `(?<${name}>[A-Za-z0-9_$][A-Za-z0-9_$-]*)`;
    } else {
      pattern += `\\k<${name}>`;
    }
    last = m.index + m[0].length;
  }
  pattern += escapeRegExp(template.slice(last));
  return { regex: new RegExp(pattern, "g"), names };
}

export function renderTemplate(replace: string, captures: Record<string, string>): string {
  return replace.replace(
    /\$([vx])(\d+)/g,
    (tok, kind: string, n: string) => captures[`${kind}${n}`] ?? tok,
  );
}

function findMethodSpan(text: string, leaf: string, name: string): [number, number] | undefined {
  let program: unknown;
  try {
    const result = parseSync(leaf, text, { sourceType: "script" }) as { program?: unknown };
    program = result.program;
  } catch {
    return undefined;
  }
  let found: [number, number] | undefined;
  const stack: unknown[] = [program];
  while (stack.length > 0 && !found) {
    const node = stack.pop() as Record<string, unknown> | null;
    if (!node || typeof node !== "object") continue;
    const key = node["key"] as Record<string, unknown> | undefined;
    const type = node["type"];
    if (
      (type === "MethodDefinition" || type === "PropertyDefinition" || type === "Property") &&
      key &&
      key["name"] === name &&
      typeof node["start"] === "number" &&
      typeof node["end"] === "number"
    ) {
      found = [node["start"] as number, node["end"] as number];
      break;
    }
    for (const value of Object.values(node)) {
      if (Array.isArray(value)) {
        for (const item of value) if (item && typeof item === "object") stack.push(item);
      } else if (value && typeof value === "object") {
        stack.push(value);
      }
    }
  }
  return found;
}

export function scopeWindow(text: string, leaf: string, scope?: ScopeV2): [number, number] {
  let start = 0;
  let end = text.length;
  if (!scope) return [start, end];
  const methodSpan = scope.method ? findMethodSpan(text, leaf, scope.method) : undefined;
  if (scope.method && !methodSpan) return [0, 0]; // fail closed: renamed method must not widen scope
  if (methodSpan) {
    [start, end] = methodSpan;
  } else if (scope.property) {
    const span = findMethodSpan(text, leaf, scope.property);
    if (!span) return [0, 0];
    [start, end] = span;
  }
  if (scope.moduleId !== undefined) {
    const idx = text.search(new RegExp(`(?<![0-9])${scope.moduleId}:(?=[(])`));
    if (idx < 0) return [0, 0]; // fail closed on missing module id
    if (idx >= 0) {
      start = Math.max(start, idx);
      const rest = text.slice(idx + 1);
      const next = rest.search(/,\d+:\(/);
      if (next >= 0) end = Math.min(end, idx + 1 + next);
    }
  }
  if (scope.afterMarker) {
    const idx = text.indexOf(scope.afterMarker, start);
    if (idx >= 0) start = idx + scope.afterMarker.length;
    else return [end, end];
  }
  if (scope.beforeMarker) {
    const idx = text.indexOf(scope.beforeMarker, start);
    if (idx >= 0) end = Math.min(end, idx);
    else return [start, start];
  }
  return [start, end];
}

export function findAnchorsInText(
  text: string,
  leaf: string,
  patch: Pick<PatchV2, "find" | "template" | "scope">,
): AnchorMatch[] {
  const template = patch.template ?? patch.find;
  if (!template) return [];
  const [wStart, wEnd] = scopeWindow(text, leaf, patch.scope);
  const window = text.slice(wStart, wEnd);
  const matches: AnchorMatch[] = [];
  if (/\$[vx]\d+/.test(template)) {
    const { regex, names } = templateToRegex(template);
    for (const m of window.matchAll(regex)) {
      const captures: Record<string, string> = {};
      for (const name of names) captures[name] = m.groups?.[name] ?? "";
      if (Object.entries(captures).some(([k, v]) => k.startsWith("v") && CAPTURE_KEYWORDS.has(v))) {
        continue; // identifier capture landed on a keyword: not a real site
      }
      const offset = wStart + (m.index ?? 0);
      matches.push({
        leaf,
        offset,
        end: offset + m[0].length,
        context: text.slice(Math.max(0, offset - 60), offset + 60),
        captures,
      });
    }
  } else {
    let from = 0;
    for (;;) {
      const idx = window.indexOf(template, from);
      if (idx < 0) break;
      const offset = wStart + idx;
      matches.push({
        leaf,
        offset,
        end: offset + template.length,
        context: text.slice(Math.max(0, offset - 60), offset + 60),
        captures: {},
      });
      from = idx + Math.max(1, template.length);
    }
  }
  return matches;
}

export function findAnchors(index: StockIndex, leaf: string, patch: PatchV2): AnchorMatch[] {
  const text = index.blobs.get(leaf)?.toString("utf8") ?? "";
  return findAnchorsInText(text, leaf, patch);
}
