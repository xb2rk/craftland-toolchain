import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

import { AsarLeaf, ParsedAsar, buildAsar } from "../../src/asar/archive";

export interface SyntheticArchive {
  data: Buffer;
  blobs: Map<string, Buffer>;
}

/** Build a small flat ASAR without going through parse, for unit tests. */
export function makeArchive(files: Record<string, string | Buffer>): SyntheticArchive {
  const paths = Object.keys(files);
  const headerFiles: Record<string, unknown> = {};
  const leaves = new Map<string, AsarLeaf>();
  const blobs = new Map<string, Buffer>();
  for (const path of paths) {
    const node: AsarLeaf = { size: 0, offset: "0" };
    headerFiles[path] = node;
    leaves.set(path, node);
    blobs.set(
      path,
      Buffer.isBuffer(files[path])
        ? (files[path] as Buffer)
        : Buffer.from(files[path] as string, "utf8"),
    );
  }
  const parsed: ParsedAsar = {
    header: { files: headerFiles },
    leaves,
    order: paths,
    dataBase: 0,
    headerSize: 0,
  };
  return { data: buildAsar(parsed, blobs), blobs };
}

export function writeTree(root: string, files: Record<string, string>): void {
  for (const [rel, content] of Object.entries(files)) {
    const path = join(root, rel);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, content);
  }
}
