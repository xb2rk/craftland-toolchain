import { existsSync, mkdirSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

import { applyCatalog } from "./apply";
import { loadCatalog, selectActive, validateCatalogDir } from "./catalog";
import { diagnose, rebaseDiff } from "./diagnose";
import { buildReport, evaluateGates } from "./gates";
import { openStock, buildCandidate } from "./stock";

export interface CliIO {
  stdout: (line: string) => void;
  stderr: (line: string) => void;
}

export const DEFAULT_IO: CliIO = {
  stdout: (line) => process.stdout.write(`${line}\n`),
  stderr: (line) => process.stderr.write(`${line}\n`),
};

interface Flags {
  positional: string[];
  map: Map<string, string | true>;
  multi: Map<string, string[]>;
}

function parseFlags(args: readonly string[]): Flags {
  const positional: string[] = [];
  const map = new Map<string, string | true>();
  const multi = new Map<string, string[]>();
  for (let i = 0; i < args.length; i++) {
    const a = args[i]!;
    if (a.startsWith("--")) {
      const key = a.slice(2);
      const next = args[i + 1];
      if (next !== undefined && !next.startsWith("--")) {
        map.set(key, next);
        multi.set(key, [...(multi.get(key) ?? []), next]);
        i++;
      } else {
        map.set(key, true);
      }
    } else {
      positional.push(a);
    }
  }
  return { positional, map, multi };
}

function flagStr(flags: Flags, key: string): string | undefined {
  const v = flags.map.get(key);
  return typeof v === "string" ? v : undefined;
}
function flagBool(flags: Flags, key: string): boolean {
  return flags.map.get(key) === true;
}

function studioDir(): string {
  const env = process.env.CRAFTLAND_STUDIO_DIR;
  if (env) return resolve(env);
  const local = process.env.LOCALAPPDATA;
  return local ? resolve(local, "Programs", "Craftland Studio") : "";
}

function isInside(child: string, parent: string): boolean {
  const rel = child.toLowerCase().startsWith(parent.toLowerCase());
  return rel;
}

function runtimeDir(): string {
  const candidates = [
    join(__dirname, "..", "runtime"),
    join(__dirname, "..", "..", "..", "runtime"),
  ];
  for (const c of candidates) {
    if (existsSync(join(c, "snippets"))) return c;
  }
  return candidates[0]!;
}

function writeAtomic(path: string, data: Buffer | string): void {
  mkdirSync(dirname(resolve(path)), { recursive: true });
  const tmp = `${resolve(path)}.tmp-${process.pid}`;
  writeFileSync(tmp, data);
  renameSync(tmp, path);
}

function usage(io: CliIO): void {
  for (const line of [
    "usage: asar-v2 <command> [flags]",
    "  snapshot --stock <asar> --out <json|->",
    "  validate [--catalog <dir>] [dir]",
    "  catalog validate <dir>",
    "  catalog list [--catalog <dir>] [--status production|trial|probe|retired]",
    "  catalog show <id> [--catalog <dir>]",
    "  diagnose --stock <asar> --catalog <dir> [--out <json>]",
    "  rebase --stock <asar> --catalog <dir> --out <diff.json> [--dry-run]",
    "  build --stock <asar> --catalog <dir> --out <candidate.asar> [--strict] [--dry-run] [--report <json>] [--only id...] [--exclude id...]",
    "  verify --stock <asar> --catalog <dir> [--strict] [--report <json>]",
  ]) {
    io.stdout(line);
  }
}

export function run(argv: readonly string[], io: CliIO = DEFAULT_IO): number {
  try {
    const command = argv[0];
    if (!command || command === "help" || command === "--help") {
      usage(io);
      return command ? 0 : 1;
    }
    const flags = parseFlags(argv.slice(1));

    if (command === "validate" || (command === "catalog" && flags.positional[0] === "validate")) {
      const dir =
        flagStr(flags, "catalog") ??
        (command === "catalog" ? flags.positional[1] : flags.positional[0]) ??
        "catalog";
      if (!dir) throw new Error("validate requires a catalog dir");
      const errors = validateCatalogDir(dir);
      if (errors.length > 0) {
        for (const e of errors) io.stderr(e);
        return 1;
      }
      const catalog = loadCatalog(dir);
      io.stdout(
        `catalog validate: OK (${catalog.specs.length} spec(s), selection=${catalog.selection.length})`,
      );
      return 0;
    }

    if (command === "catalog" && flags.positional[0] === "list") {
      const dir = flagStr(flags, "catalog") ?? flags.positional[1] ?? "catalog";
      const status = flagStr(flags, "status");
      const catalog = loadCatalog(dir);
      const specs = catalog.specs
        .filter((s) => !status || s.status === status)
        .sort((a, b) => a.id.localeCompare(b.id));
      for (const spec of specs) {
        const patches = spec.targets.reduce((acc, t) => acc + t.patches.length, 0);
        const active = catalog.selection.includes(spec.id) ? "active" : "-";
        io.stdout(`${spec.id}\t${spec.status}\t${active}\tpatches=${patches}\t${spec.title}`);
      }
      io.stdout(`total=${specs.length}`);
      return 0;
    }

    if (command === "catalog" && flags.positional[0] === "show") {
      const dir = flagStr(flags, "catalog") ?? "catalog";
      const id = flags.positional[1] ?? flagStr(flags, "id");
      if (!id) throw new Error("catalog show requires a spec id");
      const catalog = loadCatalog(dir);
      const spec = catalog.specs.find((s) => s.id === id);
      if (!spec) {
        io.stderr(`catalog show: unknown spec id '${id}'`);
        return 1;
      }
      for (const line of JSON.stringify(spec, null, 2).split("\n")) io.stdout(line);
      return 0;
    }

    if (command === "snapshot") {
      const stock = flagStr(flags, "stock") ?? flags.positional[0];
      const out = flagStr(flags, "out");
      if (!stock) throw new Error("snapshot requires --stock");
      const index = openStock(stock);
      const snap = {
        baselineId: index.baselineId,
        stockSha256: index.stockSha256,
        version: index.version,
        leaves: index.leaves,
        entryMap: Object.fromEntries([...index.entryMap.entries()].sort()),
        chunkCount: index.chunkMap.size,
      };
      if (out && out !== "-") writeAtomic(out, `${JSON.stringify(snap, null, 2)}\n`);
      io.stdout(JSON.stringify(snap));
      return 0;
    }

    if (command === "diagnose" || command === "rebase") {
      const stock = flagStr(flags, "stock");
      const catalogDir = flagStr(flags, "catalog") ?? flags.positional[0];
      if (!stock || !catalogDir) throw new Error(`${command} requires --stock and --catalog`);
      const catalog = loadCatalog(catalogDir);
      const index = openStock(stock);
      const results = diagnose(catalog, index, {
        repoRoot: process.cwd(),
        runtimeDir: runtimeDir(),
      });
      for (const d of results) {
        io.stdout(
          `${d.status} ${d.specId}#${d.patchId} leaf=${d.leaf ?? "-"} matches=${d.matches} offsets=[${d.offsets.join(",")}] ${d.message}`,
        );
      }
      const counts = results.reduce<Record<string, number>>((acc, d) => {
        acc[d.status] = (acc[d.status] ?? 0) + 1;
        return acc;
      }, {});
      io.stdout(`diagnose: ${JSON.stringify(counts)} baseline=${index.baselineId}`);
      const out = flagStr(flags, "out");
      if (command === "rebase") {
        const diff = {
          baselineId: index.baselineId,
          stockSha256: index.stockSha256,
          counts,
          ...rebaseDiff(catalog, results),
        };
        if (out && !flagBool(flags, "dry-run")) {
          writeAtomic(out, `${JSON.stringify(diff, null, 2)}\n`);
        }
        io.stdout(`rebase: ${diff.changes.length} change(s) proposed (catalog not modified)`);
        return 0;
      }
      if (out) {
        writeAtomic(
          out,
          `${JSON.stringify({ baselineId: index.baselineId, stockSha256: index.stockSha256, counts, results }, null, 2)}\n`,
        );
      }
      return results.some((d) => d.status !== "MATCH") ? 1 : 0;
    }

    if (command === "build" || command === "verify") {
      const stock = flagStr(flags, "stock");
      const catalogDir = flagStr(flags, "catalog");
      const out = flagStr(flags, "out");
      if (!stock || !catalogDir) throw new Error(`${command} requires --stock and --catalog`);
      if (command === "build" && !out) throw new Error("build requires --out");
      const stockAbs = resolve(stock);
      if (out && resolve(out) === stockAbs)
        throw new Error("refusing to overwrite stock archive with --out");
      const studio = studioDir();
      if (out && studio && isInside(resolve(out), studio)) {
        throw new Error(`refusing to write candidate into the live install dir: ${out}`);
      }
      const catalog = loadCatalog(catalogDir);
      const only = flags.multi.get("only") ?? [];
      const exclude = new Set(flags.multi.get("exclude") ?? []);
      const ids = only.length > 0 ? only.filter((id) => !exclude.has(id)) : undefined;
      const { selected } = selectActive(catalog, ids);
      if (
        catalog.specs.some((s) => s.id === "publish-route") &&
        !selected.some((s) => s.id === "publish-route") &&
        !flagBool(flags, "allow-unlabeled-publish")
      ) {
        throw new Error(
          "selection does not include 'publish-route'; Studio Build/Publish would reach the compiler wrapper unlabeled (pass --allow-unlabeled-publish to override deliberately)",
        );
      }
      const index = openStock(stock);
      const result = applyCatalog(index, selected, {
        repoRoot: process.cwd(),
        runtimeDir: runtimeDir(),
        log: (l) => io.stdout(l),
      });
      const problems = evaluateGates(catalog, index, result, selected, {
        syntaxCheck: !flagBool(flags, "no-syntax-check"),
      });
      const report = buildReport(catalog, index, result, problems);
      io.stdout(`stock sha256: ${index.stockSha256}`);
      io.stdout(`baseline: ${index.baselineId} version=${index.version} leaves=${index.leaves}`);
      io.stdout(`active spec set: ${selected.length} spec(s) selected`);
      for (const spec of selected) io.stdout(`  ACTIVE ${spec.id}`);
      for (const p of problems)
        io.stderr(`PROBLEM ${p.code} ${p.specId ?? ""}#${p.patchId ?? ""}: ${p.message}`);
      io.stdout(`patched leaves (${result.patchedPaths.length}):`);
      for (const p of result.patchedPaths) io.stdout(`  ${p}`);
      io.stdout(`problems: ${problems.length}`);
      const reportPath = flagStr(flags, "report");
      if (reportPath) writeAtomic(reportPath, `${JSON.stringify(report, null, 2)}\n`);
      // Problems already include apply errors (post-disposition), so a
      // disposition-covered duplicate does not block, but any unsuppressed
      // problem refuses the candidate with or without --strict.
      void flagBool(flags, "strict");
      if (problems.length > 0) {
        io.stderr(
          `asar-v2: refusing to build (${result.errors.length} apply error(s), ${problems.length} problem(s))`,
        );
        return 1;
      }
      if (command === "build" && !flagBool(flags, "dry-run")) {
        const candidate = buildCandidate(index, result.replacements);
        writeAtomic(out!, candidate);
        io.stdout(
          `out sha256: ${require("node:crypto").createHash("sha256").update(candidate).digest("hex")}`,
        );
      }
      if (flagBool(flags, "dry-run"))
        io.stdout(`DRY-RUN OK: no output written (--out ${out ?? "-"} untouched)`);
      return 0;
    }

    throw new Error(`unknown command ${JSON.stringify(command)}`);
  } catch (err) {
    io.stderr(`asar-v2: ${(err as Error).message}`);
    return 1;
  }
}

if (require.main === module) {
  process.exitCode = run(process.argv.slice(2));
}
