import { cpSync, existsSync, mkdirSync } from "node:fs";
import { join } from "node:path";

export function copyRuntimeAssets(): string {
  const src = join(__dirname, "..", "..", "..", "runtime");
  const dest = join(__dirname, "..", "..", "runtime");
  if (!existsSync(src)) {
    return dest;
  }
  mkdirSync(dest, { recursive: true });
  cpSync(src, dest, { recursive: true });
  return dest;
}

if (require.main === module) {
  process.stdout.write(`runtime assets: ${copyRuntimeAssets()}\n`);
}
