// Specs commands: stage, inventory, list, validate, and module audit.

import { extractBlobs, parseAsar, verifyUnchanged } from "../asar/archive";
import { formatAnchorReport, loadAnchorAllowlist } from "../specs/anchor";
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
import { buildInventoryMarkdown } from "../specs/inventory";
import { loadSpecs, validateSpecs } from "../specs/load";
import {
  evaluateSignatures,
  loadSignatureRegistry,
  printSignatureReport,
} from "../specs/signatures";
import { stageCombined } from "../specs/stage";
import { DENY_LIST } from "../specs/types";
import { readSpecSelection } from "./build";
import { sha256 } from "./fs";
import type { CliIO, Flags } from "./types";
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

export function resolveExtractedChunk(dir: string, prefix: string): string {
  const names = readdirSync(dir)
    .filter((name) => {
      if (!name.startsWith(`${prefix}.`) || !name.endsWith(".js")) {
        return false;
      }
      const rest = name.slice(prefix.length + 1, -".js".length);
      return rest !== "" && !rest.includes(".");
    })
    .sort();
  if (names.length !== 1) {
    throw new Error(
      `expected exactly 1 extracted chunk "${prefix}.*.js" under ${dir}, got ${names.length}`,
    );
  }
  return join(dir, names[0] as string);
}

export function auditSpecs(flags: Flags, io: CliIO): number {
  if (!flags.stock || !flags.specs) {
    throw new Error("specs audit requires --stock and --specs");
  }
  const stock = readFileSync(flags.stock);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  const unchanged = verifyUnchanged(stock);
  io.stdout(`stock: ${flags.stock}`);
  io.stdout(`stock size: ${stock.length} bytes  sha256: ${sha256(stock)}`);
  io.stdout(
    `leaves: ${parsed.leaves.size}  unchanged_repack=${unchanged ? "byte-identical" : "MISMATCH"}`,
  );
  const { selected, skipped } = readSpecSelection(flags.specs, flags.only, flags.exclude);
  io.stdout(`specs: ${selected.length} selected, ${skipped.length} skipped`);
  const denied = selected.filter((spec) => DENY_LIST.has(spec.id)).map((spec) => spec.id);
  if (denied.length > 0) {
    io.stdout(`deny-listed selected: ${denied.join(", ")}`);
  }
  let problems = unchanged ? 0 : 1;

  const allow = loadAnchorAllowlist(flags.specs);
  const anchor = formatAnchorReport(selected, allow ?? []);
  for (const line of anchor.lines) {
    io.stdout(line);
  }
  if (allow !== null) {
    problems += anchor.unallowlisted;
  }

  const chunks = chunkMap(blobs);
  const texts = windowTexts(blobs);
  const minLitLen = flags.minLitLen ?? DEFAULT_MIN_LIT_LEN;
  const dupMaxChunks = flags.dupMaxChunks ?? DEFAULT_DUP_MAX_CHUNKS;
  const { results, replaceFileRecords } = scanDuplicates(
    selected,
    texts,
    minLitLen,
    dupMaxChunks,
    pathResolver(blobs, chunks),
  );
  printDuplicateReport(io.stdout, results, replaceFileRecords, texts.size, minLitLen, dupMaxChunks);
  const dupAllow = loadDupAllowlist(flags.specs);
  const nBadDup = printDuplicateGateReport(io.stdout, results, dupAllow ?? [], chunks);
  if (dupAllow !== null) {
    problems += nBadDup;
  } else {
    io.stdout(`dupscan gate: no dupscan-allowlist.json in ${flags.specs}`);
  }

  const reg = loadSignatureRegistry(flags.specs);
  if (reg) {
    const rep = evaluateSignatures(selected, blobs, chunks, reg);
    problems += printSignatureReport(rep, io.stdout);
  } else {
    io.stdout(`signature dispositions: no signatures.json in ${flags.specs}`);
  }
  io.stdout(`audit problems: ${problems}`);
  return problems === 0 ? 0 : 1;
}

export function specsCommand(flags: Flags, io: CliIO): number {
  const action = flags.positional[0];
  if (action === "audit") {
    return auditSpecs(flags, io);
  }
  if (action === "stage") {
    if (!flags.specs || !flags.out) {
      throw new Error("specs stage requires --specs and --out");
    }
    stageCombined(flags.specs, flags.out);
    io.stdout(`staged spec catalog: ${flags.out}`);
    return 0;
  }
  if (action === "inventory") {
    const invDir = flags.positional[1];
    if (!invDir) {
      throw new Error("specs inventory requires a specs directory");
    }
    const markdown = buildInventoryMarkdown(invDir);
    if (flags.out) {
      const target = resolve(flags.out);
      mkdirSync(dirname(target), { recursive: true });
      writeFileSync(target, markdown);
      io.stdout(`wrote spec inventory to: ${target}`);
    } else {
      io.stdout(markdown);
    }
    return 0;
  }
  const dir = flags.positional[1];
  if (!action || !dir) {
    throw new Error("specs requires an action and directory: specs list|validate <dir>");
  }
  if (action === "list") {
    const specs = loadSpecs(dir);
    for (const spec of specs) {
      io.stdout(`${spec.id}\t${spec.risk}\t${spec.title}`);
    }
    io.stdout(`total=${specs.length}`);
    return 0;
  }
  if (action === "validate") {
    const errors = validateSpecs(dir);
    if (errors.length > 0) {
      for (const error of errors) {
        io.stderr(error);
      }
      return 1;
    }
    io.stdout(`specs validate: OK (${loadSpecs(dir).length} spec(s))`);
    return 0;
  }
  throw new Error(`unknown specs action ${JSON.stringify(action)}`);
}
