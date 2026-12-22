import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import {
  closeSync,
  existsSync,
  fsyncSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  readdirSync,
  readFileSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync,
  writeSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, isAbsolute, join, relative, resolve } from "node:path";

import {
  AsarFormatError,
  buildAsar,
  extractBlobs,
  parseAsar,
  verifyUnchanged,
} from "./asar/archive";
import {
  activeSelection,
  idsOf,
  loadSpecFile,
  loadSpecs,
  selectActive,
  selectSpecs,
  validateSpecs,
} from "./specs/load";
import { applySpecs } from "./specs/apply";
import { formatAnchorReport, loadAnchorAllowlist } from "./specs/anchor";
import { chunkMap } from "./specs/chunk";
import {
  DEFAULT_DUP_MAX_CHUNKS,
  DEFAULT_MIN_LIT_LEN,
  loadDupAllowlist,
  pathResolver,
  printDuplicateGateReport,
  printDuplicateReport,
  scanDuplicates,
  windowTexts,
} from "./specs/dupscan";
import {
  evaluateSignatures,
  loadSignatureRegistry,
  printSignatureReport,
} from "./specs/signatures";
import { stageCombined } from "./specs/stage";
import { buildInventoryMarkdown } from "./specs/inventory";
import { DENY_LIST, Spec, SpecError } from "./specs/types";
import { generateCowTest } from "./accept/cow";
import { auditModules } from "./loader/audit";
import { generateLoaderSpec, LOADER_SPEC_ID } from "./loader/genSpec";
import { syncPatchmods, SyncError } from "./loader/sync";
import { verifyAnchors } from "./loader/verifyAnchors";
import { verifyCandidate } from "./loader/verifyCandidate";
import { isInside } from "./util/path";

export interface CliIO {
  stdout: (line: string) => void;
  stderr: (line: string) => void;
}

const DEFAULT_IO: CliIO = {
  stdout: (line) => process.stdout.write(`${line}\n`),
  stderr: (line) => process.stderr.write(`${line}\n`),
};

interface Flags {
  stock?: string;
  specs?: string;
  out?: string;
  extractedDir?: string;
  only: string[];
  exclude: string[];
  noExtract: boolean;
  noSyntaxCheck: boolean;
  strictAnchors: boolean;
  allowRejected: boolean;
  strictDupes: boolean;
  strictSignatures: boolean;
  help: boolean;
  positional: string[];
  spec?: string;
  runtime?: string;
  source?: string;
  dest?: string;
  liveInstall?: string;
  apply: boolean;
  allowLive: boolean;
  outputDir?: string;
  report?: string;
  studioDir?: string;
  candidate?: string;
  chunk?: string;
  dryRun: boolean;
  minLitLen?: number;
  dupMaxChunks?: number;
  check: boolean;
}

function parseFlags(args: readonly string[]): Flags {
  const flags: Flags = {
    only: [],
    exclude: [],
    noExtract: false,
    noSyntaxCheck: false,
    strictAnchors: false,
    allowRejected: false,
    strictDupes: false,
    strictSignatures: false,
    help: false,
    positional: [],
    apply: false,
    allowLive: false,
    dryRun: false,
    check: false,
  };
  const takeValue = (index: number, name: string): string => {
    const value = args[index + 1];
    if (value === undefined || value.startsWith("--")) {
      throw new Error(`missing value for ${name}`);
    }
    return value;
  };
  const takePositiveInt = (index: number, name: string): number => {
    const raw = takeValue(index, name);
    const value = Number(raw);
    if (!Number.isInteger(value) || value < 1) {
      throw new Error(`${name} must be >= 1 (got ${JSON.stringify(raw)})`);
    }
    return value;
  };
  for (let i = 0; i < args.length; i++) {
    const arg = args[i] as string;
    switch (arg) {
      case "--help":
      case "-h":
        flags.help = true;
        break;
      case "--stock":
      case "--base":
        flags.stock = takeValue(i, arg);
        i++;
        break;
      case "--specs":
      case "--specs-dir":
        flags.specs = takeValue(i, arg);
        i++;
        break;
      case "--out":
        flags.out = takeValue(i, arg);
        i++;
        break;
      case "--extracted-dir":
        flags.extractedDir = takeValue(i, arg);
        i++;
        break;
      case "--only":
        flags.only.push(takeValue(i, arg));
        i++;
        break;
      case "--exclude":
        flags.exclude.push(takeValue(i, arg));
        i++;
        break;
      case "--no-extract":
        flags.noExtract = true;
        break;
      case "--no-syntax-check":
        flags.noSyntaxCheck = true;
        break;
      case "--strict-anchors":
        flags.strictAnchors = true;
        break;
      case "--allow-rejected":
        flags.allowRejected = true;
        break;
      case "--strict-dupes":
        flags.strictDupes = true;
        break;
      case "--strict-signatures":
        flags.strictSignatures = true;
        break;
      case "--spec":
        flags.spec = takeValue(i, arg);
        i++;
        break;
      case "--runtime":
      case "--loader-dir":
        flags.runtime = takeValue(i, arg);
        i++;
        break;
      case "--dry-run":
        flags.dryRun = true;
        break;
      case "--min-lit-len":
        flags.minLitLen = takePositiveInt(i, arg);
        i++;
        break;
      case "--dup-max-chunks":
        flags.dupMaxChunks = takePositiveInt(i, arg);
        i++;
        break;
      case "--check":
        flags.check = true;
        break;
      case "--source":
        flags.source = takeValue(i, arg);
        i++;
        break;
      case "--dest":
        flags.dest = takeValue(i, arg);
        i++;
        break;
      case "--live-install":
        flags.liveInstall = takeValue(i, arg);
        i++;
        break;
      case "--apply":
        flags.apply = true;
        break;
      case "--allow-live":
        flags.allowLive = true;
        break;
      case "--output-dir":
        flags.outputDir = takeValue(i, arg);
        i++;
        break;
      case "--report":
        flags.report = takeValue(i, arg);
        i++;
        break;
      case "--studio-dir":
        flags.studioDir = takeValue(i, arg);
        i++;
        break;
      case "--candidate":
        flags.candidate = takeValue(i, arg);
        i++;
        break;
      case "--chunk":
        flags.chunk = takeValue(i, arg);
        i++;
        break;
      default:
        if (arg.startsWith("-")) {
          throw new Error(`unknown flag ${arg}`);
        }
        flags.positional.push(arg);
        break;
    }
  }
  return flags;
}

function usage(): string[] {
  return [
    "craftland asar toolchain",
    "",
    "Usage:",
    "  asar-tool list <archive>",
    "  asar-tool extract <archive> <out-dir>",
    "  asar-tool verify <archive>",
    "  asar-tool build [--stock <archive>] --specs <dir> --out <archive> [flags]",
    "  asar-tool validate <specs-dir>",
    "  asar-tool specs list <dir>",
    "  asar-tool specs validate <dir>",
    "  asar-tool specs audit --stock <archive> --specs <dir> [--only <id>...] [--exclude <id>...]",
    "  asar-tool specs inventory <dir> [--out <file>]",
    "  asar-tool specs stage --specs <master-dir> --out <staging-dir>",
    "  asar-tool loader gen-spec --runtime <dist/runtime> --out <loader.spec.json> [--check]",
    "  asar-tool loader audit --stock <archive> --runtime <dist/runtime> [--specs <staged-specs-dir>]",
    "  asar-tool loader sync --source <dist/runtime> --dest <dir> [--apply] [--allow-live]",
    "  asar-tool loader verify-anchors|anchors --stock <archive> --spec <loader.spec.json>",
    "  asar-tool loader build --stock <archive> --spec <loader.spec.json> --out <archive>",
    "  asar-tool loader verify-candidate|verify --stock <archive> --candidate <archive> --spec <loader.spec.json> --output-dir <dir>",
    "  asar-tool accept cow-test [--chunk <file>] [--out <file>]",
    "",
    "Aliases: --base = --stock, --specs-dir = --specs, --loader-dir = --runtime.",
    "Build flags:",
    "  --only <id>            apply only this spec (repeatable)",
    "  --exclude <id>         skip this spec (repeatable)",
    "  --extracted-dir <dir>  where to write patched leaves (default <out>/extracted)",
    "  --no-extract           do not write patched leaves",
    "  --no-syntax-check      skip node --check on patched .js leaves",
    "  --dry-run              run all checks/apply in memory; write nothing (output untouched)",
    "  --min-lit-len <n>      minimum quoted-literal length for the duplicate scan (default 24)",
    "  --dup-max-chunks <n>   literal is distinctive when present in at most N window chunks (default 8)",
    "  --strict-anchors       fail on short unallowlisted find anchors",
    "  --allow-rejected       allow ADR-004 deny-listed specs deliberately",
    "  --strict-dupes         fail when uncovered duplicate candidates lack a dupscan-allowlist entry",
    "  --strict-signatures    fail when signature dispositions are missing, stale or unsupported",
  ];
}

function sha256(data: Buffer): string {
  return createHash("sha256").update(data).digest("hex");
}

function readSpecSelection(specsDir: string, only: readonly string[], exclude: readonly string[]) {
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

function safeExtractPath(root: string, leaf: string): string {
  if (leaf === "" || isAbsolute(leaf) || leaf.includes("\u0000")) {
    throw new AsarFormatError(`unsafe leaf path ${JSON.stringify(leaf)}`);
  }
  const target = resolve(root, leaf);
  const rel = relative(resolve(root), target);
  if (rel === "" || rel.startsWith("..") || isAbsolute(rel)) {
    throw new AsarFormatError(`leaf path escapes extraction root: ${leaf}`);
  }
  return target;
}

function extractAll(archivePath: string, outDir: string, io: CliIO): number {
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

function listArchive(archivePath: string, io: CliIO): number {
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

function verifyArchive(archivePath: string, io: CliIO): number {
  const data = readFileSync(archivePath);
  const parsed = parseAsar(data);
  const ok = verifyUnchanged(data);
  io.stdout(`leaves=${parsed.leaves.size} unchanged_repack=${ok ? "byte-identical" : "MISMATCH"}`);
  return ok ? 0 : 1;
}

function checkNodeSyntax(replacements: ReadonlyMap<string, Buffer>): void {
  const jsLeaves = [...replacements.entries()]
    .filter(([path]) => path.endsWith(".js"))
    .sort(([a], [b]) => a.localeCompare(b));
  if (jsLeaves.length === 0) {
    return;
  }
  const dir = mkdtempSync(join(tmpdir(), "craftland-asar-nodecheck-"));
  try {
    for (const [path, data] of jsLeaves) {
      const file = join(dir, `${sha256(Buffer.from(path)).slice(0, 16)}.js`);
      writeFileSync(file, data);
      const result = spawnSync(process.execPath, ["--check", file], { encoding: "utf8" });
      if (result.status !== 0) {
        const detail = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim().slice(0, 600);
        throw new Error(`node --check failed for ${path}:\n${detail}`);
      }
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function writeAtomic(path: string, data: Buffer): void {
  mkdirSync(dirname(path), { recursive: true });
  const tmp = join(dirname(path), `.${Date.now()}-${process.pid}.partial`);
  const fd = openSync(tmp, "w");
  try {
    writeSync(fd, data);
    fsyncSync(fd);
  } finally {
    closeSync(fd);
  }
  try {
    renameSync(tmp, path);
  } catch (err) {
    rmSync(tmp, { force: true });
    throw err;
  }
}

function runAuxGates(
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

function buildArchive(flags: Flags, io: CliIO): number {
  return runBuildArchive(flags, io);
}

function findDefaultStock(): string {
  const candidates: string[] = [];
  if (process.env.CRAFTLAND_STOCK_ASAR) {
    candidates.push(resolve(process.env.CRAFTLAND_STOCK_ASAR));
  }
  const studio = defaultStudioDir();
  if (studio !== "") {
    const resources = join(studio, "resources");
    candidates.push(join(resources, "app.asar.stock-50f8678c"), join(resources, "app.asar"));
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

function runBuildArchive(flags: Flags, io: CliIO): number {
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

function defaultStudioDir(): string {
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

function loaderBuild(flags: Flags, io: CliIO): number {
  if (!flags.stock || !flags.spec || !flags.out) {
    throw new Error("loader build requires --stock, --spec and --out");
  }
  if (!existsSync(flags.spec)) {
    throw new Error(`spec not found: ${flags.spec} (run loader gen-spec first)`);
  }
  const spec = loadSpecFile(flags.spec);
  if (spec.id !== LOADER_SPEC_ID) {
    throw new Error(
      `loader builder refuses non-loader spec id: ${JSON.stringify(spec.id)} (${flags.spec})`,
    );
  }
  if (spec.files.length === 0) {
    throw new Error("spec 'files' must be a non-empty list");
  }
  if (!existsSync(flags.stock)) {
    throw new Error(`stock asar not found: ${flags.stock}`);
  }
  const outAbs = resolve(flags.out);
  const outputDir = resolve(flags.outputDir ?? dirname(outAbs));
  const studioDir = flags.studioDir ? resolve(flags.studioDir) : defaultStudioDir();
  if (studioDir !== "" && isInside(outAbs, studioDir)) {
    throw new Error(`refusing to write candidate into the live install dir: ${flags.out}`);
  }
  if (!isInside(outAbs, outputDir)) {
    throw new Error(`refusing --out outside output root ${outputDir}: ${flags.out}`);
  }

  const stock = readFileSync(flags.stock);
  const parsed = parseAsar(stock);
  const blobs = extractBlobs(parsed, stock);
  io.stdout(`base asar: ${flags.stock}`);
  io.stdout(`stock leaves: ${parsed.leaves.size}`);
  if (!verifyUnchanged(stock)) {
    throw new Error("repacker does not reproduce stock byte-for-byte; aborting");
  }
  io.stdout(`unchanged repack == stock: true ${stock.length} vs ${stock.length}`);

  const applied = applySpecs([spec], blobs, { repoRoot: process.cwd(), log: io.stdout });
  const output = buildAsar(parsed, blobs, applied.replacements);
  if (!flags.noSyntaxCheck) {
    checkNodeSyntax(applied.replacements);
  }

  const reparsed = parseAsar(output);
  const reBlobs = extractBlobs(reparsed, output);
  let bad = 0;
  for (const [path, blob] of reBlobs) {
    const want = applied.replacements.get(path) ?? blobs.get(path);
    if (!want || !blob.equals(want)) {
      bad++;
      io.stdout(`MISMATCH leaf: ${path}`);
    }
  }
  io.stdout(`verify leaves: ${reparsed.leaves.size} mismatches: ${bad}`);
  if (bad > 0) {
    throw new Error("verification failed, candidate NOT installed");
  }
  writeAtomic(outAbs, output);
  io.stdout(`wrote ${outAbs} size ${output.length} delta ${output.length - stock.length}`);
  io.stdout(`candidate sha256: ${sha256(output)}`);
  io.stdout(`stock sha256:     ${sha256(stock)}`);

  if (!flags.noExtract) {
    const extracted = resolve(flags.extractedDir ?? join(outputDir, "extracted"));
    if (extracted === outputDir || !isInside(extracted, outputDir)) {
      throw new Error(`refusing --extracted-dir outside output root ${outputDir}: ${extracted}`);
    }
    if (existsSync(extracted)) {
      rmSync(extracted, { recursive: true, force: true });
    }
    for (const [leaf, data] of applied.replacements) {
      const target = safeExtractPath(extracted, leaf);
      mkdirSync(dirname(target), { recursive: true });
      writeFileSync(target, data);
    }
    io.stdout(`extracted patched leaves to: ${extracted} (${applied.replacements.size} files)`);
  }
  io.stdout("PATCH BUILD OK (candidate only; live app.asar untouched)");
  return 0;
}

function defaultLoaderSpecPath(): string {
  const cwd = process.cwd();
  const candidates = [
    join(cwd, "specs", "generated", "loader.spec.json"),
    join(cwd, "specs", "loader.spec.json"),
    join(cwd, "asar", "specs", "generated", "loader.spec.json"),
    join(cwd, "asar", "specs", "loader.spec.json"),
  ];
  for (const candidate of candidates) {
    if (existsSync(candidate)) {
      return candidate;
    }
  }
  return candidates[0] as string;
}

function loaderCommand(flags: Flags, io: CliIO): number {
  const action = flags.positional[0];
  if (action === "gen-spec") {
    if (!flags.runtime) {
      throw new Error("loader gen-spec requires --runtime (or --loader-dir)");
    }
    const generated = generateLoaderSpec({ runtimeDir: flags.runtime, log: io.stdout });
    const outAbs = resolve(flags.out ?? defaultLoaderSpecPath());
    if (flags.check) {
      let current: string;
      try {
        current = readFileSync(outAbs, "utf8");
      } catch (err) {
        throw new Error(`loader gen-spec --check cannot read ${outAbs}: ${(err as Error).message}`);
      }
      if (current !== generated.text) {
        io.stderr(`stale: ${outAbs} does not match snippets (regenerate with loader gen-spec)`);
        return 1;
      }
      io.stdout(`ok: ${basename(outAbs)} is up to date`);
      return 0;
    }
    mkdirSync(dirname(outAbs), { recursive: true });
    writeFileSync(outAbs, generated.text);
    io.stdout(`wrote ${outAbs} (${generated.spec.files.length} anchor(s))`);
    return 0;
  }
  if (action === "sync") {
    if (!flags.source || !flags.dest) {
      throw new Error("loader sync requires --source and --dest");
    }
    syncPatchmods({
      sourceRoot: flags.source,
      destRoot: flags.dest,
      liveInstall: flags.liveInstall ?? defaultStudioDir(),
      allowLive: flags.allowLive,
      apply: flags.apply,
      out: io.stdout,
    });
    return 0;
  }
  if (action === "audit") {
    if (!flags.stock || !flags.runtime) {
      throw new Error("loader audit requires --stock and --runtime");
    }
    const result = auditModules({
      stockPath: flags.stock,
      runtimeDir: flags.runtime,
      specsDir: flags.specs,
      out: io.stdout,
    });
    return result.ok ? 0 : 1;
  }
  if (action === "verify-anchors" || action === "anchors") {
    if (!flags.stock || !flags.spec) {
      throw new Error("loader verify-anchors requires --stock and --spec");
    }
    const result = verifyAnchors({
      stockPath: flags.stock,
      specPath: flags.spec,
      out: io.stdout,
    });
    if (!result.ok) {
      io.stderr(`ANCHOR VERIFY FAILED: ${result.failures} required anchor(s) failed`);
      return 1;
    }
    io.stdout(
      "ANCHOR VERIFY OK: every loader find occurs exactly once in its target chunk and globally in window JS",
    );
    return 0;
  }
  if (action === "build") {
    return loaderBuild(flags, io);
  }
  if (action === "verify-candidate" || action === "verify") {
    if (!flags.stock || !flags.candidate || !flags.spec) {
      throw new Error("loader verify-candidate requires --stock, --candidate and --spec");
    }
    const outputDir = flags.outputDir ?? dirname(resolve(flags.candidate));
    verifyCandidate({
      stockPath: flags.stock,
      candidatePath: flags.candidate,
      specPath: flags.spec,
      outputDir,
      reportPath: flags.report,
      out: io.stdout,
    });
    return 0;
  }
  throw new Error(`unknown loader action ${JSON.stringify(action ?? "")}`);
}

function resolveExtractedChunk(dir: string, prefix: string): string {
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

function acceptCommand(flags: Flags, io: CliIO): number {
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

function auditSpecs(flags: Flags, io: CliIO): number {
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

function specsCommand(flags: Flags, io: CliIO): number {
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

export function run(argv: readonly string[], io: CliIO = DEFAULT_IO): number {
  try {
    const command = argv[0];
    const flags = parseFlags(argv.slice(1));
    if (flags.help || !command || command === "help") {
      for (const line of usage()) {
        io.stdout(line);
      }
      return 0;
    }
    switch (command) {
      case "list":
        if (!flags.positional[0]) {
          throw new Error("list requires an archive path");
        }
        return listArchive(flags.positional[0], io);
      case "extract":
        if (!flags.positional[0] || !flags.positional[1]) {
          throw new Error("extract requires an archive path and output directory");
        }
        return extractAll(flags.positional[0], flags.positional[1], io);
      case "verify":
        if (!flags.positional[0]) {
          throw new Error("verify requires an archive path");
        }
        return verifyArchive(flags.positional[0], io);
      case "build":
        return buildArchive(flags, io);
      case "validate": {
        const dir = flags.positional[0];
        if (!dir) {
          throw new Error("validate requires a specs directory");
        }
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
      case "specs":
        return specsCommand(flags, io);
      case "loader":
        return loaderCommand(flags, io);
      case "accept":
        return acceptCommand(flags, io);
      default:
        throw new Error(`unknown command ${JSON.stringify(command)}`);
    }
  } catch (err) {
    io.stderr(`asar-tool: ${(err as Error).message}`);
    if (err instanceof SyncError) {
      return err.kind === "usage" ? 2 : 1;
    }
    return 1;
  }
}

if (require.main === module) {
  process.exitCode = run(process.argv.slice(2));
}
