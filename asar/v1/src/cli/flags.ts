// Flag parsing and usage text for asar-tool.

import type { Flags } from "./types";

export function parseFlags(args: readonly string[]): Flags {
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

export function usage(): string[] {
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
