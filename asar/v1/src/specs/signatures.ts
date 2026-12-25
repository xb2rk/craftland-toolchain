import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { chunkMap, resolveSpecPath } from "./chunk";
import { Spec, SpecError } from "./types";

export const DISPOSITION_PATCHED = "patched";
export const DISPOSITION_ACCEPTED_MISS = "accepted-miss";
export const DISPOSITION_LOADER = "loader";

export interface Signature {
  id: string;
  moduleIds?: number[];
  markers?: string[];
  specs?: string[];
  note?: string;
}

export interface SignatureDisposition {
  signature: string;
  chunk: string;
  moduleId: number;
  disposition: string;
  reason?: string;
  loaderModule?: string;
}

export interface SignatureRegistry {
  signatures: Signature[];
  dispositions: SignatureDisposition[];
}

export interface ModuleSpan {
  chunk: string;
  moduleId: number;
  start: number;
  end: number;
  unbalanced: boolean;
}

export interface SignatureHit {
  signatureId: string;
  chunkLeaf: string;
  chunkAddress: string;
  moduleId: number;
  start: number;
  end: number;
  unbalanced: boolean;
  disposition: string;
  reason: string;
  loaderModule: string;
  patchedBy: string[];
  missing: string;
}

export interface SignatureReport {
  hits: SignatureHit[];
  missing: SignatureHit[];
  stale: SignatureDisposition[];
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function rejectUnknownFields(
  raw: Record<string, unknown>,
  allowed: readonly string[],
  where: string,
): void {
  for (const key of Object.keys(raw)) {
    if (!allowed.includes(key)) {
      throw new SpecError(`${where}: unknown field ${JSON.stringify(key)}`);
    }
  }
}

export function validateSignatureRegistry(raw: unknown): SignatureRegistry {
  if (!isRecord(raw)) {
    throw new SpecError("signature registry top level must be an object");
  }
  rejectUnknownFields(raw, ["signatures", "dispositions"], "signatures.json");
  if (!Array.isArray(raw.signatures) || raw.signatures.length === 0) {
    throw new SpecError("signatures must be a non-empty list");
  }
  if (raw.dispositions !== undefined && !Array.isArray(raw.dispositions)) {
    throw new SpecError("dispositions must be a list");
  }
  const ids = new Set<string>();
  const signatures: Signature[] = [];
  for (let i = 0; i < raw.signatures.length; i++) {
    const item = raw.signatures[i];
    const where = `signatures[${i}]`;
    if (!isRecord(item)) {
      throw new SpecError(`${where}: must be an object`);
    }
    rejectUnknownFields(item, ["id", "moduleIds", "markers", "specs", "note"], where);
    if (typeof item.id !== "string" || item.id === "") {
      throw new SpecError(`${where}: missing id`);
    }
    if (ids.has(item.id)) {
      throw new SpecError(`duplicate signature id ${JSON.stringify(item.id)}`);
    }
    ids.add(item.id);
    const moduleIds = item.moduleIds === undefined ? [] : item.moduleIds;
    const markers = item.markers === undefined ? [] : item.markers;
    if (
      !Array.isArray(moduleIds) ||
      moduleIds.some((id) => typeof id !== "number" || !Number.isInteger(id))
    ) {
      throw new SpecError(`${where}: moduleIds must be integers`);
    }
    if (!Array.isArray(markers) || markers.some((marker) => typeof marker !== "string")) {
      throw new SpecError(`${where}: markers must be strings`);
    }
    if (moduleIds.length === 0 && markers.length === 0) {
      throw new SpecError(`signature ${JSON.stringify(item.id)}: give moduleIds and/or markers`);
    }
    for (const id of moduleIds as number[]) {
      if (id < 0) {
        throw new SpecError(`signature ${JSON.stringify(item.id)}: negative module id ${id}`);
      }
    }
    for (const marker of markers as string[]) {
      if (marker === "") {
        throw new SpecError(`signature ${JSON.stringify(item.id)}: empty marker`);
      }
    }
    if (
      item.specs !== undefined &&
      (!Array.isArray(item.specs) || item.specs.some((s) => typeof s !== "string"))
    ) {
      throw new SpecError(`${where}: specs must be strings`);
    }
    if (item.note !== undefined && typeof item.note !== "string") {
      throw new SpecError(`${where}: note must be a string`);
    }
    signatures.push({
      id: item.id,
      moduleIds: moduleIds as number[],
      markers: markers as string[],
      ...(item.specs !== undefined ? { specs: item.specs as string[] } : {}),
      ...(item.note !== undefined ? { note: item.note as string } : {}),
    });
  }

  const dispositions: SignatureDisposition[] = [];
  const seen = new Set<string>();
  const rows = (raw.dispositions ?? []) as unknown[];
  for (let i = 0; i < rows.length; i++) {
    const item = rows[i];
    const where = `dispositions[${i}]`;
    if (!isRecord(item)) {
      throw new SpecError(`${where}: must be an object`);
    }
    rejectUnknownFields(
      item,
      ["signature", "chunk", "moduleId", "disposition", "reason", "loaderModule"],
      where,
    );
    if (typeof item.signature !== "string" || !ids.has(item.signature)) {
      throw new SpecError(`${where}: unknown signature ${JSON.stringify(item.signature)}`);
    }
    if (typeof item.chunk !== "string" || item.chunk === "") {
      throw new SpecError(`${where} (${item.signature}): missing chunk`);
    }
    if (
      typeof item.moduleId !== "number" ||
      !Number.isInteger(item.moduleId) ||
      item.moduleId < 0
    ) {
      throw new SpecError(`${where} (${item.signature}): negative or non-integer moduleId`);
    }
    const disposition = item.disposition;
    if (
      disposition !== DISPOSITION_PATCHED &&
      disposition !== DISPOSITION_ACCEPTED_MISS &&
      disposition !== DISPOSITION_LOADER
    ) {
      throw new SpecError(
        `${where} (${item.signature}): disposition must be patched|accepted-miss|loader, got ${JSON.stringify(disposition)}`,
      );
    }
    if (
      disposition === DISPOSITION_ACCEPTED_MISS &&
      (typeof item.reason !== "string" || item.reason === "")
    ) {
      throw new SpecError(
        `${where} (${item.signature} ${item.chunk}#${item.moduleId}): accepted-miss requires a reason`,
      );
    }
    if (
      disposition === DISPOSITION_LOADER &&
      (typeof item.loaderModule !== "string" || item.loaderModule === "")
    ) {
      throw new SpecError(
        `${where} (${item.signature} ${item.chunk}#${item.moduleId}): loader requires loaderModule`,
      );
    }
    const key = `${item.signature}\u0000${item.chunk}\u0000${item.moduleId}`;
    if (seen.has(key)) {
      throw new SpecError(
        `duplicate disposition for ${item.signature} ${item.chunk} module ${item.moduleId}`,
      );
    }
    seen.add(key);
    dispositions.push({
      signature: item.signature as string,
      chunk: item.chunk as string,
      moduleId: item.moduleId as number,
      disposition: disposition as string,
      ...(typeof item.reason === "string" && item.reason !== "" ? { reason: item.reason } : {}),
      ...(typeof item.loaderModule === "string" && item.loaderModule !== ""
        ? { loaderModule: item.loaderModule }
        : {}),
    });
  }
  return { signatures, dispositions };
}

export function parseSignatureRegistry(text: string): SignatureRegistry {
  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch (err) {
    throw new SpecError(`signatures.json: invalid JSON: ${(err as Error).message}`);
  }
  return validateSignatureRegistry(raw);
}

/** Load `signatures.json`; null when absent. Malformed is an error. */
export function loadSignatureRegistry(dir: string): SignatureRegistry | null {
  const path = existsSync(join(dir, "signatures.json"))
    ? join(dir, "signatures.json")
    : join(dir, "registry", "signatures.json");
  let data: string;
  try {
    data = readFileSync(path, "utf8");
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === "ENOENT") {
      return null;
    }
    throw new SpecError(`${path}: ${(err as Error).message}`);
  }
  try {
    return parseSignatureRegistry(data);
  } catch (err) {
    if (err instanceof SpecError) {
      throw new SpecError(`${path}: ${err.message}`);
    }
    throw err;
  }
}

const WEBPACK_MODULE_RE =
  /(?:^|[{,])\s*"?(\d+)"?\s*:\s*(?:async\s*)?(?:\((?:[^(){}]*)\)\s*=>|function\s*\((?:[^(){}]*)\))\s*\{/dg;

function matchBrace(masked: Buffer, open: number): { end: number; ok: boolean } {
  let depth = 0;
  for (let i = open; i < masked.length; i++) {
    const c = masked[i];
    if (c === 0x7b) {
      depth++;
    } else if (c === 0x7d) {
      depth--;
      if (depth === 0) {
        return { end: i, ok: true };
      }
    }
  }
  return { end: 0, ok: false };
}

interface MaskFrame {
  template: boolean;
  subst: boolean;
  depth: number;
  lastValue: boolean;
  hasLast: boolean;
}

function regexAllowingKeyword(word: string): boolean {
  switch (word) {
    case "return":
    case "typeof":
    case "instanceof":
    case "in":
    case "of":
    case "new":
    case "delete":
    case "void":
    case "case":
    case "do":
    case "else":
    case "yield":
    case "await":
    case "throw":
      return true;
    default:
      return false;
  }
}

function isJSIdentStart(c: number): boolean {
  return (
    c === 0x5f || c === 0x24 || (c >= 0x61 && c <= 0x7a) || (c >= 0x41 && c <= 0x5a) || c >= 0x80
  );
}

function isJSIdentPart(c: number): boolean {
  return isJSIdentStart(c) || (c >= 0x30 && c <= 0x39);
}

function scanRegexLiteral(b: Buffer, start: number): { end: number; ok: boolean } {
  let j = start + 1;
  let inClass = false;
  while (j < b.length) {
    const c = b[j];
    if (c === 0x5c) {
      j += 2;
      continue;
    }
    if (c === 0x5b) {
      inClass = true;
    } else if (c === 0x5d) {
      inClass = false;
    } else if (c === 0x0a) {
      return { end: 0, ok: false };
    } else if (c === 0x2f && !inClass) {
      let end = j + 1;
      while (end < b.length && isJSIdentPart(b[end] as number)) {
        end++;
      }
      return { end, ok: true };
    }
    j++;
  }
  return { end: 0, ok: false };
}

/**
 * Same-length copy of JS source with string, comment, template-text and
 * regex contents blanked to spaces (newlines preserved). Code, including
 * template substitutions, stays verbatim.
 */
export function maskJS(text: Buffer): Buffer {
  const b = text;
  const out = Buffer.from(b);
  const blank = (a: number, z: number): void => {
    const end = Math.min(z, out.length);
    for (let i = a; i < end; i++) {
      if (out[i] !== 0x0a) {
        out[i] = 0x20;
      }
    }
  };
  const stack: MaskFrame[] = [
    { template: false, subst: false, depth: 0, lastValue: false, hasLast: false },
  ];
  let i = 0;
  while (i < b.length) {
    if (stack[stack.length - 1]!.template) {
      const c = b[i];
      if (c === 0x5c) {
        blank(i, i + 2);
        i += 2;
      } else if (c === 0x60) {
        blank(i, i + 1);
        i++;
        stack.pop();
        if (stack.length > 0) {
          const nt = stack[stack.length - 1]!;
          nt.lastValue = true;
          nt.hasLast = true;
        }
      } else if (c === 0x24 && i + 1 < b.length && b[i + 1] === 0x7b) {
        i += 2;
        stack.push({ template: false, subst: true, depth: 1, lastValue: false, hasLast: false });
      } else {
        blank(i, i + 1);
        i++;
      }
      continue;
    }
    const top = stack[stack.length - 1]!;
    const c = b[i] as number;
    if (c === 0x20 || c === 0x09 || c === 0x0a || c === 0x0d) {
      i++;
    } else if (c === 0x2f && i + 1 < b.length && b[i + 1] === 0x2f) {
      let j = i;
      while (j < b.length && b[j] !== 0x0a) {
        j++;
      }
      blank(i, j);
      i = j;
    } else if (c === 0x2f && i + 1 < b.length && b[i + 1] === 0x2a) {
      let j = i + 2;
      while (j + 1 < b.length && !(b[j] === 0x2a && b[j + 1] === 0x2f)) {
        j++;
      }
      const end = Math.min(j + 2, b.length);
      blank(i, end);
      i = end;
    } else if (c === 0x27 || c === 0x22) {
      let j = i + 1;
      while (j < b.length) {
        if (b[j] === 0x5c) {
          j += 2;
          continue;
        }
        if (b[j] === c) {
          j++;
          break;
        }
        if (b[j] === 0x0a) {
          break;
        }
        j++;
      }
      j = Math.min(j, b.length);
      blank(i, j);
      top.lastValue = true;
      top.hasLast = true;
      i = j;
    } else if (c === 0x60) {
      blank(i, i + 1);
      i++;
      stack.push({ template: true, subst: false, depth: 0, lastValue: false, hasLast: false });
    } else if (c === 0x2f) {
      if (!top.hasLast || !top.lastValue) {
        const regex = scanRegexLiteral(b, i);
        if (regex.ok) {
          blank(i, regex.end);
          top.lastValue = true;
          top.hasLast = true;
          i = regex.end;
          continue;
        }
      }
      i++;
      top.lastValue = false;
      top.hasLast = true;
    } else if (isJSIdentStart(c)) {
      let j = i + 1;
      while (j < b.length && isJSIdentPart(b[j] as number)) {
        j++;
      }
      top.lastValue = !regexAllowingKeyword(b.subarray(i, j).toString("latin1"));
      top.hasLast = true;
      i = j;
    } else if (c >= 0x30 && c <= 0x39) {
      let j = i + 1;
      while (j < b.length && (isJSIdentPart(b[j] as number) || b[j] === 0x2e)) {
        j++;
      }
      top.lastValue = true;
      top.hasLast = true;
      i = j;
    } else if (c === 0x7b) {
      top.depth++;
      top.lastValue = false;
      top.hasLast = true;
      i++;
    } else if (c === 0x7d) {
      i++;
      top.lastValue = true;
      top.hasLast = true;
      if (top.subst) {
        top.depth--;
        if (top.depth === 0) {
          stack.pop();
        }
      }
    } else if (c === 0x29 || c === 0x5d) {
      i++;
      top.lastValue = true;
      top.hasLast = true;
    } else {
      i++;
      top.lastValue = false;
      top.hasLast = true;
    }
  }
  return out;
}

/** Module factory spans of one chunk text, in offset order. */
export function extractWebpackModules(chunk: string, text: Buffer): ModuleSpan[] {
  const masked = maskJS(text);
  const maskedText = masked.toString("latin1");
  const headers: Array<{ id: number; start: number; brace: number }> = [];
  WEBPACK_MODULE_RE.lastIndex = 0;
  for (;;) {
    const m = WEBPACK_MODULE_RE.exec(maskedText);
    if (!m) {
      break;
    }
    const id = Number.parseInt(m[1] as string, 10);
    if (!Number.isSafeInteger(id)) {
      continue;
    }
    const headerStart = m.indices?.[1]?.[0] ?? m.index;
    headers.push({ id, start: headerStart, brace: m.index + m[0].length - 1 });
  }
  const spans: ModuleSpan[] = [];
  for (let i = 0; i < headers.length; i++) {
    const h = headers[i]!;
    const match = matchBrace(masked, h.brace);
    let end: number;
    if (match.ok) {
      end = match.end + 1;
    } else if (i + 1 < headers.length) {
      end = headers[i + 1]!.start;
    } else {
      end = text.length;
    }
    spans.push({
      chunk,
      moduleId: h.id,
      start: h.start,
      end,
      unbalanced: !match.ok,
    });
  }
  return spans;
}

/** Stable spec-style address of a leaf: chunk:<id>, name:<prefix>, or path. */
export function chunkAddressOf(leaf: string, chunks: ReadonlyMap<string, string>): string {
  for (const [id, path] of chunks) {
    if (path === leaf) {
      return `chunk:${id}`;
    }
  }
  const named = nameAddressOf(leaf);
  return named === leaf ? leaf : named;
}

export function nameAddressOf(leaf: string): string {
  if (leaf.startsWith("js/")) {
    const rest = leaf.slice(3);
    const idx = rest.indexOf(".");
    if (idx > 0) {
      return `name:${rest.slice(0, idx)}`;
    }
  }
  return leaf;
}

interface ResolvedFind {
  specId: string;
  index: number;
  find: string;
}

function isWindowJsLeaf(path: string): boolean {
  return path.endsWith(".js") && !path.startsWith("node_modules/");
}

/**
 * Scan stock window chunks for signature hits and resolve each against
 * the registry dispositions and selected specs' replacement finds.
 */
export function evaluateSignatures(
  selected: readonly Spec[],
  blobs: ReadonlyMap<string, Buffer>,
  chunksIn: ReadonlyMap<string, string> | null,
  reg: SignatureRegistry,
): SignatureReport {
  let chunks = chunksIn;
  if (!chunks) {
    try {
      chunks = chunkMap(blobs);
    } catch {
      chunks = new Map();
    }
  }
  const findsByLeaf = new Map<string, ResolvedFind[]>();
  for (const spec of selected) {
    for (const entry of spec.files) {
      if (entry.replace_file) {
        continue;
      }
      let leaf: string;
      try {
        leaf = resolveSpecPath(entry.path, blobs, chunks);
      } catch {
        continue;
      }
      const list = findsByLeaf.get(leaf) ?? [];
      (entry.replacements ?? []).forEach((rule, index) => {
        list.push({ specId: spec.id, index, find: rule.find });
      });
      findsByLeaf.set(leaf, list);
    }
  }

  const dispByKey = new Map<string, number>();
  reg.dispositions.forEach((d, index) => {
    dispByKey.set(`${d.signature}\u0000${d.chunk}\u0000${d.moduleId}`, index);
  });
  const used = new Array<boolean>(reg.dispositions.length).fill(false);
  const selectedIds = new Set(selected.map((spec) => spec.id));

  const leaves = [...blobs.keys()].filter(isWindowJsLeaf).sort();
  const spansByLeaf = new Map<string, ModuleSpan[]>();
  for (const leaf of leaves) {
    spansByLeaf.set(leaf, extractWebpackModules(leaf, blobs.get(leaf) as Buffer));
  }

  const hits: SignatureHit[] = [];
  const missing: SignatureHit[] = [];
  for (const sig of reg.signatures) {
    const idSet = new Set(sig.moduleIds ?? []);
    const markers = sig.markers ?? [];
    for (const leaf of leaves) {
      const text = blobs.get(leaf) as Buffer;
      const addr = chunkAddressOf(leaf, chunks);
      for (const span of spansByLeaf.get(leaf) ?? []) {
        const seg = text.subarray(span.start, span.end).toString("utf8");
        const moduleHit = idSet.has(span.moduleId);
        let markerHit = markers.length > 0;
        for (const marker of markers) {
          if (!seg.includes(marker)) {
            markerHit = false;
            break;
          }
        }
        if (!moduleHit && !markerHit) {
          continue;
        }
        const hit: SignatureHit = {
          signatureId: sig.id,
          chunkLeaf: leaf,
          chunkAddress: addr,
          moduleId: span.moduleId,
          start: span.start,
          end: span.end,
          unbalanced: span.unbalanced,
          disposition: "",
          reason: "",
          loaderModule: "",
          patchedBy: [],
          missing: "",
        };
        for (const rf of findsByLeaf.get(leaf) ?? []) {
          if (rf.find !== "" && seg.includes(rf.find)) {
            hit.patchedBy.push(`${rf.specId}#${rf.index}`);
          }
        }
        let di = -1;
        for (const cand of [addr, leaf, nameAddressOf(leaf)]) {
          const idx = dispByKey.get(`${sig.id}\u0000${cand}\u0000${span.moduleId}`);
          if (idx !== undefined) {
            di = idx;
            break;
          }
        }
        if (span.unbalanced) {
          hit.missing = "module span unbalanced; manual disposition required";
          if (di >= 0) {
            const d = reg.dispositions[di]!;
            used[di] = true;
            hit.disposition = d.disposition;
            hit.reason = d.reason ?? "";
            hit.loaderModule = d.loaderModule ?? "";
          }
        } else if (di < 0) {
          hit.missing = "no disposition declared";
          if (hit.patchedBy.length > 0) {
            hit.missing += ` (evidence: ${hit.patchedBy.join(", ")} occur in span — declare patched)`;
          }
        } else {
          used[di] = true;
          const d = reg.dispositions[di]!;
          hit.disposition = d.disposition;
          hit.reason = d.reason ?? "";
          hit.loaderModule = d.loaderModule ?? "";
          if (d.disposition === DISPOSITION_PATCHED && hit.patchedBy.length === 0) {
            const required = sig.specs ?? [];
            const relevant = required.length === 0 || required.some((id) => selectedIds.has(id));
            if (relevant) {
              hit.missing =
                "declared patched but no selected replacement find occurs inside the module span";
            } else {
              hit.disposition = "not-selected";
              hit.reason = `patch spec(s) not selected: ${required.join(", ")}`;
            }
          }
          if (d.disposition === DISPOSITION_LOADER) {
            hit.reason = d.loaderModule ?? "";
          }
        }
        hits.push(hit);
        if (hit.missing !== "") {
          missing.push(hit);
        }
      }
    }
  }
  const stale: SignatureDisposition[] = [];
  reg.dispositions.forEach((d, index) => {
    if (!used[index]) {
      stale.push(d);
    }
  });
  return { hits, missing, stale };
}

/** Print the signature evaluation report; returns failing item count. */
export function printSignatureReport(rep: SignatureReport, out: (line: string) => void): number {
  out(
    `signature dispositions: ${rep.hits.length} hit(s), ${rep.missing.length} missing, ${rep.stale.length} stale`,
  );
  for (const h of rep.hits) {
    let status = h.disposition === "" ? "undeclared" : h.disposition;
    let detail = h.reason;
    if (h.missing !== "") {
      status = "MISSING";
      detail = h.missing;
    }
    out(
      `  [${h.signatureId}] ${h.chunkAddress} module ${h.moduleId} span[${h.start}:${h.end}] ${status} patched-by=${h.patchedBy.join(",")} detail=${detail}`,
    );
  }
  for (const d of rep.stale) {
    out(
      `  STALE disposition ${d.signature} ${d.chunk} module ${d.moduleId} (${d.disposition}) matches no hit`,
    );
  }
  return rep.missing.length + rep.stale.length;
}
