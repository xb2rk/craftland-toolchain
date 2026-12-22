import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { extractBlobs, parseAsar } from "../asar/archive";
import { chunkMap, resolveSpecPath } from "../specs/chunk";
import { loadSignatureRegistry } from "../specs/signatures";
import {
  chunkAddressOf,
  DISPOSITION_LOADER,
  extractWebpackModules,
  type ModuleSpan,
  type SignatureRegistry,
} from "../specs/signatures";
import { parseManifest } from "./manifest";
import type { PatchmodManifest, PatchmodModuleEntry } from "./types";

export interface AuditCheck {
  name: string;
  ok: boolean;
  detail: string;
}

export interface ModuleAuditResult {
  ok: boolean;
  checks: AuditCheck[];
  failures: string[];
}

export interface ModuleAuditOptions {
  stockPath: string;
  /** Built runtime root holding manifest.json + modules/*.js. */
  runtimeDir: string;
  /** Optional specs dir holding signatures.json (loader dispositions). */
  specsDir?: string;
  out?: (line: string) => void;
}

const REQUIRED_HELPERS: Record<string, string[]> = {
  "log-method-filters": ["_proto-scan"],
  "cache-uptodate": ["_proto-scan"],
};

function requiredModules(entry: PatchmodModuleEntry): string[] {
  return REQUIRED_HELPERS[entry.id ?? ""] ?? [];
}

function moduleOptionNumber(entry: PatchmodModuleEntry, key: string): number | null {
  const value = entry.options?.[key];
  return typeof value === "number" ? value : null;
}

function moduleOptionString(entry: PatchmodModuleEntry, key: string): string | null {
  const value = entry.options?.[key];
  return typeof value === "string" ? value : null;
}

/**
 * Audit patchmod module bindings against a real stock ASAR: manifest
 * module files and relative requires exist, options.moduleId hints hit
 * a real webpack module span, loader dispositions resolve to real
 * signature hits, and known DI/token bindings survive the stock update.
 */
export function auditModules(options: ModuleAuditOptions): ModuleAuditResult {
  const out = options.out ?? (() => {});
  if (!existsSync(options.stockPath)) {
    throw new Error(`stock asar not found: ${options.stockPath}`);
  }
  const manifestPath = join(options.runtimeDir, "manifest.json");
  if (!existsSync(manifestPath)) {
    throw new Error(`manifest not found: ${manifestPath}`);
  }
  const manifest: PatchmodManifest = parseManifest(
    readFileSync(manifestPath, "utf8"),
    manifestPath,
  );

  const checks: AuditCheck[] = [];
  const failures: string[] = [];
  const record = (name: string, ok: boolean, detail: string): void => {
    checks.push({ name, ok, detail });
    out(`${ok ? "PASS" : "FAIL"} ${name}${detail ? ` -- ${detail}` : ""}`);
    if (!ok) {
      failures.push(detail ? `${name}: ${detail}` : name);
    }
  };

  const raw = readFileSync(options.stockPath);
  const parsed = parseAsar(raw);
  const blobs = extractBlobs(parsed, raw);
  const chunks = chunkMap(blobs);
  const leaves = [...blobs.keys()]
    .filter((leaf) => leaf.endsWith(".js") && !leaf.startsWith("node_modules/"))
    .sort();
  const spansByLeaf = new Map<string, ModuleSpan[]>();
  for (const leaf of leaves) {
    spansByLeaf.set(leaf, extractWebpackModules(leaf, blobs.get(leaf) as Buffer));
  }
  const spansById = new Map<number, Array<{ leaf: string; span: ModuleSpan }>>();
  for (const [leaf, spans] of spansByLeaf) {
    for (const span of spans) {
      const list = spansById.get(span.moduleId) ?? [];
      list.push({ leaf, span });
      spansById.set(span.moduleId, list);
    }
  }
  const allLeafText = leaves
    .map((leaf) => (blobs.get(leaf) as Buffer).toString("latin1"))
    .join("\n");

  out(`stock: ${options.stockPath} (${raw.length} bytes, leaves=${parsed.leaves.size})`);
  out(`runtime: ${options.runtimeDir} (modules=${manifest.modules.length})`);

  for (const entry of manifest.modules) {
    const id = entry.id ?? entry.file;
    const modulePath = join(options.runtimeDir, ...entry.file.split("/"));
    record(`module file ${id}`, existsSync(modulePath), entry.file);
    for (const helper of requiredModules(entry)) {
      const helperFile = join(options.runtimeDir, "modules", `${helper}.js`);
      record(`helper ${helper} for ${id}`, existsSync(helperFile), `modules/${helper}.js`);
    }
    const hint = moduleOptionNumber(entry, "moduleId");
    if (hint !== null) {
      const hits = spansById.get(hint) ?? [];
      const where = hits
        .map((hit) => `${chunkAddressOf(hit.leaf, chunks)}#${hit.span.moduleId}`)
        .join(", ");
      record(
        `moduleId hint ${id}=${hint}`,
        hits.length > 0,
        hits.length > 0 ? `hits=[${where}]` : `module ${hint} not present in any window leaf`,
      );
    }
    if (id === "compile-dedupe") {
      const diId = moduleOptionNumber(entry, "diModuleId") ?? 32492;
      const tokenId = moduleOptionNumber(entry, "tokenModuleId") ?? 95228;
      const factoryId = moduleOptionNumber(entry, "tokenFactoryModuleId") ?? 71727;
      const tokenName = moduleOptionString(entry, "tokenName") ?? "reserved.mod.ugclanguage";
      const hostId = moduleOptionNumber(entry, "hostModuleId") ?? 26194;
      const diHits = spansById.get(diId) ?? [];
      const tokenHits = spansById.get(tokenId) ?? [];
      const factoryHits = spansById.get(factoryId) ?? [];
      record(
        "compile-dedupe DI container",
        diHits.length > 0,
        `moduleId ${diId} hits=${diHits.length}`,
      );
      record(
        "compile-dedupe token/factory",
        tokenHits.length > 0 || factoryHits.length > 0,
        `token moduleId ${tokenId} hits=${tokenHits.length}, factory ${factoryId} hits=${factoryHits.length}`,
      );
      record(
        "compile-dedupe token name",
        allLeafText.includes(tokenName),
        JSON.stringify(tokenName),
      );
      const hostHits = spansById.get(hostId) ?? [];
      if (hostHits.length === 0) {
        out(
          `WARN compile-dedupe fallback hostModuleId ${hostId} not present in stock (DI path primary; consider re-baselining the option)`,
        );
      }
    }
    if (id === "startup-cache" && options.specsDir) {
      const hookSpecFlat = join(options.specsDir, "loader-protocol-hook.spec.json");
      const hookSpecNested = join(options.specsDir, "loader", "loader-protocol-hook.spec.json");
      const hookFound = existsSync(hookSpecFlat) || existsSync(hookSpecNested);
      record(
        "startup-cache loader-protocol-hook spec",
        hookFound,
        hookFound
          ? "loader-protocol-hook.spec.json in specs root or specs/loader/"
          : "loader-protocol-hook.spec.json beside specs or under specs/loader/",
      );
    }
  }

  if (options.specsDir) {
    const registry: SignatureRegistry | null = loadSignatureRegistry(options.specsDir);
    if (!registry) {
      out(`signature registry: none in ${options.specsDir}`);
    } else {
      const moduleIds = new Set(manifest.modules.map((entry) => entry.id ?? entry.file));
      for (const disp of registry.dispositions) {
        if (disp.disposition !== DISPOSITION_LOADER) {
          continue;
        }
        const loaderModule = disp.loaderModule ?? "";
        const declared = moduleIds.has(loaderModule);
        record(
          `loader disposition ${disp.signature} -> ${loaderModule}`,
          declared,
          `${disp.chunk}#${disp.moduleId}`,
        );
        let leaf: string | null = null;
        try {
          leaf = resolveSpecPath(disp.chunk, blobs, chunks);
        } catch {
          leaf = null;
        }
        const hit =
          leaf !== null &&
          (spansByLeaf.get(leaf) ?? []).some(
            (span) => span.moduleId === disp.moduleId && !span.unbalanced,
          );
        record(
          `loader disposition hit ${disp.signature} ${disp.chunk}#${disp.moduleId}`,
          hit,
          hit ? `leaf=${leaf}` : "no balanced module span at the declared address",
        );
        const sig = registry.signatures.find((item) => item.id === disp.signature);
        if (sig && leaf) {
          const text = (blobs.get(leaf) as Buffer).toString("utf8");
          const markers = sig.markers ?? [];
          const allMarkers = markers.length > 0 && markers.every((marker) => text.includes(marker));
          record(`loader disposition markers ${disp.signature}`, allMarkers, markers.join(" | "));
        }
      }
    }
  } else {
    out("signature dispositions: skipped (pass --specs to audit loader dispositions)");
  }

  out(
    `module audit: ${checks.length - failures.length}/${checks.length} checks pass, ${failures.length} failure(s)`,
  );
  return { ok: failures.length === 0, checks, failures };
}
