import { isUtf8 } from "node:buffer";

export interface TextReplacement {
  find: string;
  replace: string;
  /** Exact occurrences required; defaults to 1. */
  count?: number;
}

export class TextPatchError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "TextPatchError";
  }
}

export function previewFind(find: string, limit = 90): string {
  const chars = Array.from(find);
  if (chars.length > limit) {
    return `${JSON.stringify(chars.slice(0, limit).join(""))}...`;
  }
  return JSON.stringify(find);
}

/**
 * Apply find/replace rules sequentially (cumulative). Each find must
 * occur exactly `count` times in the current text; a mismatch aborts
 * without writing anything.
 */
export function applyTextReplacements(data: Buffer, rules: readonly TextReplacement[]): Buffer {
  if (!isUtf8(data)) {
    throw new TextPatchError("leaf is not valid UTF-8");
  }
  let text = data.toString("utf8");
  for (const rule of rules) {
    const expected = rule.count ?? 1;
    if (rule.find.length === 0) {
      throw new TextPatchError("empty 'find'");
    }
    if (!Number.isInteger(expected) || expected < 1) {
      throw new TextPatchError(`invalid occurrence count ${expected}`);
    }
    const actual = text.split(rule.find).length - 1;
    if (actual !== expected) {
      throw new TextPatchError(
        `expected ${expected} occurrence(s), got ${actual} for: ${previewFind(rule.find)}`,
      );
    }
    text = text.split(rule.find).join(rule.replace);
  }
  return Buffer.from(text, "utf8");
}
