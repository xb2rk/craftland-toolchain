import { isAbsolute, relative, resolve, sep } from "node:path";

/**
 * True when `path` resolves to `parent` itself or a descendant of it.
 * Mirrors Python's `Path.relative_to` check used by the old tooling.
 */
export function isInside(path: string, parent: string): boolean {
  const target = resolve(path);
  const root = resolve(parent);
  const rel = relative(root, target);
  if (rel === "") {
    return true;
  }
  return rel !== ".." && !rel.startsWith(`..${sep}`) && !isAbsolute(rel);
}
