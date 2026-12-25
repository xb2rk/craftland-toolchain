// Loader commands: build the generated loader spec, sync patchmods, verify candidates.

import { buildAsar, extractBlobs, parseAsar, verifyUnchanged } from "../asar/archive";
import { auditModules } from "../loader/audit";
import { LOADER_SPEC_ID, generateLoaderSpec } from "../loader/genSpec";
import { syncPatchmods } from "../loader/sync";
import { verifyAnchors } from "../loader/verifyAnchors";
import { verifyCandidate } from "../loader/verifyCandidate";
import { applySpecs } from "../specs/apply";
import { loadSpecFile } from "../specs/load";
import { isInside } from "../util/path";
import { defaultStudioDir } from "./build";
import { checkNodeSyntax, safeExtractPath, sha256, writeAtomic } from "./fs";
import type { CliIO, Flags } from "./types";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";

export function loaderBuild(flags: Flags, io: CliIO): number {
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

export function defaultLoaderSpecPath(): string {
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

export function loaderCommand(flags: Flags, io: CliIO): number {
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
