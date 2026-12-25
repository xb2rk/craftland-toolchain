import { readFileSync } from "node:fs";
import { join } from "node:path";

import { Spec } from "../specs/types";
import { DEFAULT_ANCHORS, LoaderAnchor } from "./anchors";

export interface GenerateSpecOptions {
  /** Built runtime root containing `snippets/*.js`. */
  runtimeDir: string;
  anchors?: readonly LoaderAnchor[];
  log?: (line: string) => void;
}

export interface GeneratedSpec {
  spec: Spec;
  /** Serialized spec JSON with trailing newline (2-space indent). */
  text: string;
}

export const LOADER_SPEC_ID = "loader";
export const LOADER_SPEC_TITLE =
  "v2 asar-loader bootstrap (M1 background head + R1 editorview/gameview/index heads, fail-safe)";

/**
 * Render the loader spec from the built snippet files. Each replacement
 * prepends the trimmed snippet and keeps the stock anchor verbatim.
 */
export function generateLoaderSpec(options: GenerateSpecOptions): GeneratedSpec {
  const log = options.log ?? (() => {});
  const anchors = options.anchors ?? DEFAULT_ANCHORS;
  const files: Spec["files"] = [];
  for (const anchor of anchors) {
    const snippetPath = join(options.runtimeDir, ...anchor.snippetFile.split("/"));
    let raw: string;
    try {
      raw = readFileSync(snippetPath, "utf8");
    } catch (err) {
      throw new Error(`snippet not found: ${snippetPath}: ${(err as Error).message}`);
    }
    const snippet = raw.trim();
    if (snippet === "") {
      throw new Error(`empty snippet: ${snippetPath}`);
    }
    log(`${anchor.label}: ${anchor.path} <- ${anchor.snippetFile} (${snippet.length} chars)`);
    files.push({
      path: anchor.path,
      replacements: [
        {
          find: anchor.find,
          replace: `${snippet};${anchor.find}`,
          count: 1,
        },
      ],
    });
  }
  const spec: Spec = {
    id: LOADER_SPEC_ID,
    title: LOADER_SPEC_TITLE,
    risk: "medium",
    files,
  };
  return { spec, text: `${JSON.stringify(spec, null, 2)}\n` };
}
