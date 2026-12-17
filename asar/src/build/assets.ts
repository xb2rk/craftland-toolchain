import { copyFileSync, mkdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

/** Package root (the `asar/` directory), derived from the compiled file location. */
export function packageRoot(): string {
  return resolve(__dirname, "..", "..", "..");
}

/**
 * Copy non-code runtime assets (manifest.json) next to the compiled
 * snippets/modules so `dist/runtime/` is a complete patchmod layout.
 */
export function copyRuntimeAssets(root: string = packageRoot()): string {
  const src = join(root, "runtime", "manifest.json");
  const dest = join(root, "dist", "runtime", "manifest.json");
  mkdirSync(dirname(dest), { recursive: true });
  copyFileSync(src, dest);
  return dest;
}
