import type { StockIndex } from "./stock";
import type { TargetV2 } from "./types";

export class ResolveError extends Error {}

export function resolveTarget(
  index: StockIndex,
  specId: string,
  target: TargetV2["selector"],
): string {
  const { kind, value } = target;
  const fail = (candidates: string[]): never => {
    const list = candidates.length > 0 ? candidates.join(", ") : "(none)";
    throw new ResolveError(
      `[${specId}] ${kind}:${value} resolves to ${candidates.length} leave(s) [${list}], want exactly 1`,
    );
  };
  switch (kind) {
    case "chunk": {
      const leaf = index.chunkMap.get(value);
      if (!leaf || !index.blobs.has(leaf)) fail(leaf ? [leaf] : []);
      return leaf!;
    }
    case "entry": {
      const leaf = index.entryMap.get(value);
      if (!leaf) {
        const prefix = `js/${value}.`;
        fail(
          [...index.blobs.keys()].filter((k) => k.startsWith(prefix) && k.endsWith(".js")).sort(),
        );
      }
      return leaf!;
    }
    case "literal": {
      if (!index.blobs.has(value)) fail([]);
      return value;
    }
    case "leafPrefix": {
      const prefix = `js/${value}.`;
      const matches = [...index.blobs.keys()]
        .filter((k) => k.startsWith(prefix) && k.endsWith(".js"))
        .sort();
      if (matches.length !== 1) fail(matches);
      return matches[0]!;
    }
    case "symbol": {
      const matches = [...index.blobs.keys()]
        .filter(
          (k) => k.endsWith(".js") && (index.blobs.get(k)?.toString("utf8") ?? "").includes(value),
        )
        .sort();
      if (matches.length !== 1) fail(matches);
      return matches[0]!;
    }
    case "module": {
      const prefix = `js/${value}.`;
      const matches = [...index.blobs.keys()]
        .filter((k) => k.startsWith(prefix) && k.endsWith(".js"))
        .sort();
      if (matches.length !== 1) fail(matches);
      return matches[0]!;
    }
  }
}
