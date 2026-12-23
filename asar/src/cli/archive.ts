// Read-only archive inspection commands (extract / list / verify).

import { extractBlobs, parseAsar, verifyUnchanged } from "../asar/archive";
import { safeExtractPath } from "./fs";
import type { CliIO } from "./types";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";

export function extractAll(archivePath: string, outDir: string, io: CliIO): number {
  const data = readFileSync(archivePath);
  const parsed = parseAsar(data);
  const blobs = extractBlobs(parsed, data);
  const root = resolve(outDir);
  for (const [leaf, blob] of blobs) {
    const target = safeExtractPath(root, leaf);
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, blob);
  }
  io.stdout(`extracted ${blobs.size} leaf/leaves to ${root}`);
  return 0;
}

export function listArchive(archivePath: string, io: CliIO): number {
  const data = readFileSync(archivePath);
  const parsed = parseAsar(data);
  io.stdout(
    `leaves=${parsed.leaves.size} dataBase=${parsed.dataBase} headerSize=${parsed.headerSize}`,
  );
  for (const path of parsed.order) {
    io.stdout(path);
  }
  return 0;
}

export function verifyArchive(archivePath: string, io: CliIO): number {
  const data = readFileSync(archivePath);
  const parsed = parseAsar(data);
  const ok = verifyUnchanged(data);
  io.stdout(`leaves=${parsed.leaves.size} unchanged_repack=${ok ? "byte-identical" : "MISMATCH"}`);
  return ok ? 0 : 1;
}
