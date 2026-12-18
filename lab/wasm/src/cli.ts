import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";

import { inspectHud } from "./inspectHud";
import { gameSourceHash, editorSourceHash, profileEditor, profileGame } from "./instrument";
import { hash } from "./wasm";

export interface CliIO {
  stdout: (line: string) => void;
  stderr: (line: string) => void;
}

const DEFAULT_IO: CliIO = {
  stdout: (line) => console.log(line),
  stderr: (line) => console.error(line),
};

function usage(): string[] {
  return [
    "lab-wasm (read-only; never writes the live Studio install)",
    "  lab-wasm hash --input <file>",
    "  lab-wasm profile-editor --input <wasm> --out <wasm>",
    "  lab-wasm profile-game --input <wasm> --out <wasm>",
    "  lab-wasm inspect-hud --input <wasm> --symbols <json> [--select <id>...]",
    "",
    `pinned editor: ${editorSourceHash}`,
    `pinned game:   ${gameSourceHash}`,
  ];
}

function parseFlags(argv: readonly string[]): {
  positional: string[];
  flags: Record<string, string>;
  list: Record<string, string[]>;
} {
  const positional: string[] = [];
  const flags: Record<string, string> = {};
  const list: Record<string, string[]> = {};
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i] as string;
    if (!arg.startsWith("--")) {
      positional.push(arg);
      continue;
    }
    const key = arg.slice(2);
    if (key === "select") {
      const values: string[] = [];
      while (argv[i + 1] !== undefined && !String(argv[i + 1]).startsWith("--")) {
        values.push(argv[++i] as string);
      }
      list[key] = values;
      continue;
    }
    const value = argv[i + 1];
    if (value === undefined || String(value).startsWith("--")) {
      throw new Error(`missing value for --${key}`);
    }
    flags[key] = value;
    i++;
  }
  return { positional, flags, list };
}

export function run(argv: readonly string[], io: CliIO = DEFAULT_IO): number {
  try {
    const { positional, flags, list } = parseFlags(argv);
    const command = positional[0];
    if (!command || command === "help" || flags.help !== undefined) {
      for (const line of usage()) io.stdout(line);
      return 0;
    }
    if (command === "hash") {
      if (!flags.input) throw new Error("hash requires --input");
      io.stdout(hash(readFileSync(resolve(flags.input))));
      return 0;
    }
    if (command === "profile-editor" || command === "profile-game") {
      if (!flags.input || !flags.out) throw new Error(`${command} requires --input and --out`);
      const input = readFileSync(resolve(flags.input));
      const output = command === "profile-editor" ? profileEditor(input) : profileGame(input);
      const out = resolve(flags.out);
      mkdirSync(dirname(out), { recursive: true });
      writeFileSync(out, output);
      io.stdout(`wrote ${out} bytes=${output.length} sha256=${hash(output)}`);
      return 0;
    }
    if (command === "inspect-hud") {
      if (!flags.input || !flags.symbols) {
        throw new Error("inspect-hud requires --input and --symbols");
      }
      const data = readFileSync(resolve(flags.input));
      const names = JSON.parse(readFileSync(resolve(flags.symbols), "utf8")) as
        | string[]
        | Record<string, string>;
      if (typeof names !== "object" || names === null) {
        throw new Error("symbols JSON must be an array or numeric-key object");
      }
      const selected = new Set((list.select ?? []).map(Number));
      if (selected.size === 0) {
        throw new Error("inspect-hud requires at least one --select <function-id>");
      }
      for (const row of inspectHud(data, names, selected)) {
        io.stdout(JSON.stringify(row));
      }
      return 0;
    }
    throw new Error(`unknown command ${JSON.stringify(command)}`);
  } catch (err) {
    io.stderr(`lab-wasm: ${(err as Error).message}`);
    return 1;
  }
}

if (require.main === module) {
  process.exitCode = run(process.argv.slice(2));
}
