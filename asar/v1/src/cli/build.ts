// Candidate build: spec selection, aux gates, and applying specs to a stock archive.

import { buildAsar, extractBlobs, parseAsar, verifyUnchanged } from "../asar/archive";
import { formatAnchorReport, loadAnchorAllowlist } from "../specs/anchor";
import { applySpecs } from "../specs/apply";
import { chunkMap } from "../specs/chunk";
import {
  DEFAULT_DUP_MAX_CHUNKS,
  DEFAULT_MIN_LIT_LEN,
  loadDupAllowlist,
  pathResolver,
  printDuplicateGateReport,
  printDuplicateReport,
  scanDuplicates,
  windowTexts,
} from "../specs/dupscan";
import { activeSelection, loadSpecs, selectActive, selectSpecs } from "../specs/load";
import {
  evaluateSignatures,
  loadSignatureRegistry,
  printSignatureReport,
} from "../specs/signatures";
import type { Spec } from "../specs/types";
import { DENY_LIST } from "../specs/types";
import { isInside } from "../util/path";
import { checkNodeSyntax, safeExtractPath, sha256, writeAtomic } from "./fs";
import type { CliIO, Flags } from "./types";
import { existsSync, mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

export function readSpecSelection(
  specsDir: string,
  only: readonly string[],
  exclude: readonly string[],
) {
  const all = loadSpecs(specsDir);
  if (only.length > 0 || exclude.length > 0) {
    return selectSpecs(all, only, exclude);
  }
  const active = activeSelection(specsDir);
  if (active.present) {
    return selectActive(all, active.ids);
  }
  return selectSpecs(all);
}

export function runAuxGates(
  specsDir: string,
  selected: readonly Spec[],
  blobs: ReadonlyMap<string, Buffer>,
  io: CliIO,
  opts: {
    strictDupes: boolean;
    strictSignatures: boolean;
    minLitLen?: number;
    dupMaxChunks?: number;
  },
): void {
  const chunks = chunkMap(blobs);
  const texts = windowTexts(blobs);
  const minLitLen = opts.minLitLen ?? DEFAULT_MIN_LIT_LEN;
  const dupMaxChunks = opts.dupMaxChunks ?? DEFAULT_DUP_MAX_CHUNKS;
  const { results, replaceFileRecords } = scanDuplicates(
    selected,
    texts,
    minLitLen,
    dupMaxChunks,
    pathResolver(blobs, chunks),
  );
  printDuplicateReport(io.stdout, results, replaceFileRecords, texts.size, minLitLen, dupMaxChunks);
  const dupAllow = loadDupAllowlist(specsDir);
  const nBadDup = printDuplicateGateReport(io.stdout, results, dupAllow ?? [], chunks);
  if (opts.strictDupes && nBadDup > 0) {
    throw new Error(
      `--strict-dupes: ${nBadDup} uncovered duplicate candidate(s) lack a dupscan-allowlist entry (see report above); refusing to build`,
    );
  }
  const reg = loadSignatureRegistry(specsDir);
  if (opts.strictSignatures && !reg) {
    throw new Error(`--strict-signatures set but no signatures.json in ${specsDir}`);
  }
  if (reg) {
    const rep = evaluateSignatures(selected, blobs, chunks, reg);
    const nBad = printSignatureReport(rep, io.stdout);
    if (opts.strictSignatures && nBad > 0) {
      throw new Error(
        `--strict-signatures: ${nBad} signature disposition problem(s) (see report above); refusing to build`,
      );
    }
  }
}

export function buildArchive(flags: Flags, io: CliIO): number {
  return runBuildArchive(flags, io);
}

export function findDefaultStock(): string {
  const candidates: string[] = [];
  if (process.env.CRAFTLAND_STOCK_ASAR) {
    candidates.push(resolve(process.env.CRAFTLAND_STOCK_ASAR));
  }
  const studio = defaultStudioDir();
  if (studio !== "") {
    const resources = join(studio, "resources");
    candidates.push(join(resources, "app.real.asar"), join(resources, "app.asar"));
  }
  for (const candidate of candidates) {
    try {
      if (statSync(candidate).isFile()) {
        return candidate;
      }
    } catch {
      // try the next candidate
    }
  }
  throw new Error(
    `no stock app.asar found; pass --stock <archive> (checked: ${candidates.join(", ") || "no candidates"})`,
  );
}

export function runBuildArchive(flags: Flags, io: CliIO): number {
  if (!flags.specs || !flags.out) {
    throw new Error(
      "build requires --specs and --out (and --stock unless a stock is discoverable)",
    );
  }
  const stockPath = flags.stock ?? findDefaultStock();
  const stockAbs = resolve(stockPath);
  const outAbs = resolve(flags.out);
  if (stockAbs === outAbs) {
    throw new Error(`refusing to overwrite stock archive with --out: ${flags.out}`);
  }
  const studioDir = flags.studioDir ? resolve(flags.studioDir) : defaultStudioDir();
  if (studioDir !== "" && isInside(outAbs, studioDir)) {
    throw new Error(`refusing to write candidate into the live install dir: ${flags.out}`);
  }
  const stock = readFileSync(stockPath);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  if (!verifyUnchanged(stock)) {
    throw new Error("repacker does not reproduce stock byte-for-byte; aborting");
  }

  const { selected, skipped } = readSpecSelection(flags.specs, flags.only, flags.exclude);
  const denied = selected.filter((spec) => DENY_LIST.has(spec.id)).map((spec) => spec.id);
  if (denied.length > 0 && !flags.allowRejected) {
    throw new Error(
      `refusing to build: deny-listed spec(s) would be applied: ${denied.join(", ")} (ADR-004; use --allow-rejected deliberately)`,
    );
  }
  if (denied.length > 0) {
    io.stderr(`WARNING: --allow-rejected: applying deny-listed spec(s) ${denied.join(", ")}`);
  }

  const allow = loadAnchorAllowlist(flags.specs);
  const anchor = formatAnchorReport(selected, allow ?? []);
  for (const line of anchor.lines) {
    io.stdout(line);
  }
  if (flags.strictAnchors) {
    if (allow === null) {
      throw new Error(`--strict-anchors set but no anchor-allowlist.json in ${flags.specs}`);
    }
    if (anchor.unallowlisted > 0) {
      throw new Error(
        `--strict-anchors: ${anchor.unallowlisted} short find(s) lack an allowlist entry`,
      );
    }
  }

  runAuxGates(flags.specs, selected, blobs, io, {
    strictDupes: flags.strictDupes,
    strictSignatures: flags.strictSignatures,
    minLitLen: flags.minLitLen,
    dupMaxChunks: flags.dupMaxChunks,
  });

  const applied = applySpecs(selected, blobs, {
    repoRoot: process.cwd(),
    log: io.stdout,
  });
  const output = buildAsar(parsed, blobs, applied.replacements);
  if (!flags.noSyntaxCheck) {
    checkNodeSyntax(applied.replacements);
  }
  if (!flags.dryRun) {
    writeAtomic(flags.out, output);
    if (!flags.noExtract) {
      const extracted = flags.extractedDir ?? join(dirname(flags.out), "extracted");
      const root = resolve(extracted);
      if (existsSync(root)) {
        rmSync(root, { recursive: true, force: true });
      }
      for (const [leaf, data] of applied.replacements) {
        const target = safeExtractPath(root, leaf);
        mkdirSync(dirname(target), { recursive: true });
        writeFileSync(target, data);
      }
      io.stdout(`extracted patched files to: ${root} (${applied.replacements.size} files)`);
    }
  }

  io.stdout(`active spec set: ${selected.length} spec(s) selected`);
  for (const spec of selected) {
    io.stdout(`  ACTIVE ${spec.id}${DENY_LIST.has(spec.id) ? " DENY-LISTED" : ""}`);
  }
  if (skipped.length > 0) {
    io.stdout(`specs skipped/inactive: ${skipped.join(", ")}`);
  }
  for (const spec of applied.perSpec) {
    io.stdout(
      `  ${spec.id}: files=${spec.files} replacement_entries=${spec.entries} expected_occurrences=${spec.expected}`,
    );
  }
  io.stdout(`patched leaves (${applied.patchedPaths.length}):`);
  for (const path of applied.patchedPaths) {
    io.stdout(`  ${path}`);
  }
  io.stdout(`stock sha256: ${sha256(stock)}`);
  io.stdout(`out sha256: ${sha256(output)}`);
  if (flags.dryRun) {
    io.stdout(`DRY-RUN OK: no output written (--out ${flags.out} untouched)`);
  }
  return 0;
}

export function defaultStudioDir(): string {
  const env = process.env.CRAFTLAND_STUDIO_DIR;
  if (env) {
    return resolve(env);
  }
  const local = process.env.LOCALAPPDATA;
  if (!local) {
    return "";
  }
  return resolve(local, "Programs", "Craftland Studio");
}
