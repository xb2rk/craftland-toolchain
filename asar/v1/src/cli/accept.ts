// Accept commands (COW acceptance harness generation).

import { generateCowTest } from "../accept/cow";
import { resolveExtractedChunk } from "./specs";
import type { CliIO, Flags } from "./types";
import { mkdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

export function acceptCommand(flags: Flags, io: CliIO): number {
  const action = flags.positional[0];
  if (action === "cow-test") {
    const cwd = process.cwd();
    const chunkPath = flags.chunk
      ? resolve(flags.chunk)
      : resolveExtractedChunk(join(cwd, "out", "asar", "extracted", "js"), "common~");
    const outPath = resolve(flags.out ?? join(cwd, "out", "asar", "cow-test.mjs"));
    mkdirSync(dirname(outPath), { recursive: true });
    generateCowTest(chunkPath, outPath, io.stdout);
    return 0;
  }
  throw new Error(`unknown accept action ${JSON.stringify(action ?? "")}`);
}
