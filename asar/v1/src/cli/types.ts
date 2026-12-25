export interface CliIO {
  stdout: (line: string) => void;
  stderr: (line: string) => void;
}

export const DEFAULT_IO: CliIO = {
  stdout: (line) => process.stdout.write(`${line}\n`),
  stderr: (line) => process.stderr.write(`${line}\n`),
};

export interface Flags {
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
