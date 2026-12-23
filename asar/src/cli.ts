// asar-tool entry point. Command implementations live in ./cli/*;
// this file only parses flags and dispatches.
export type { CliIO } from "./cli/types";

import { acceptCommand } from "./cli/accept";
import { extractAll, listArchive, verifyArchive } from "./cli/archive";
import { buildArchive } from "./cli/build";
import { parseFlags, usage } from "./cli/flags";
import { loaderCommand } from "./cli/loader";
import { specsCommand } from "./cli/specs";
import type { CliIO, Flags } from "./cli/types";
import { DEFAULT_IO } from "./cli/types";
import { SyncError } from "./loader/sync";
import { loadSpecs, validateSpecs } from "./specs/load";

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
