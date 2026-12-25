// asar-v2 entry point. Full command implementations land in later tasks.
export interface CliIO {
  stdout: (line: string) => void;
  stderr: (line: string) => void;
}

export const DEFAULT_IO: CliIO = {
  stdout: (line) => process.stdout.write(`${line}\n`),
  stderr: (line) => process.stderr.write(`${line}\n`),
};

export function run(argv: readonly string[], io: CliIO = DEFAULT_IO): number {
  void argv;
  io.stderr("asar-v2: not implemented yet");
  return 1;
}

if (require.main === module) {
  process.exitCode = run(process.argv.slice(2));
}
