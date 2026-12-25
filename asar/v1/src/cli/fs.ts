// Small filesystem/process helpers shared by the CLI command implementations.

import { AsarFormatError } from "../asar/archive";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  closeSync,
  fsyncSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  renameSync,
  rmSync,
  writeFileSync,
  writeSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, isAbsolute, join, relative, resolve } from "node:path";

export function sha256(data: Buffer): string {
  return createHash("sha256").update(data).digest("hex");
}

export function checkNodeSyntax(replacements: ReadonlyMap<string, Buffer>): void {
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

export function writeAtomic(path: string, data: Buffer): void {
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

export function safeExtractPath(root: string, leaf: string): string {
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
