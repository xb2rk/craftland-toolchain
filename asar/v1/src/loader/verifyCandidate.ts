import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

import { extractBlobs, parseAsar } from "../asar/archive";
import { applyTextReplacements, TextReplacement } from "../asar/text";
import { chunkMap, resolveSpecPath } from "../specs/chunk";
import { loadSpecFile } from "../specs/load";
import { isInside } from "../util/path";

export interface VerifyCandidateOptions {
  stockPath: string;
  candidatePath: string;
  specPath: string;
  /** Root where the temporary `_verify_chunks-candidate2` dir is written. */
  outputDir: string;
  reportPath?: string;
  out?: (line: string) => void;
}

export interface VerifyCheck {
  check: string;
  ok: boolean;
  detail: string;
}

export interface NodeCheckResult {
  path: string;
  exit_code: number;
  ok: boolean;
  chunk: string;
}

export interface VerifyCandidateReport {
  stock: { path: string; size: number; sha256: string; leaves: number };
  candidate2: { path: string; size: number; sha256: string; leaves: number };
  expected_differing_leaves: string[];
  differing_leaves: string[];
  checks: VerifyCheck[];
  node_checks: NodeCheckResult[];
  ok: boolean;
  failures: string[];
}

const COMMON_STRINGS = ["_patchmods", "manifest.json", "DISABLE", "manifest unparseable"];

const MAIN_STRINGS = [
  ...COMMON_STRINGS,
  "__patchLoaderMainV2",
  "main: no _patchmods manifest found",
  "main: DISABLE present",
  "wrapProtocol",
];

const RENDERER_STRINGS = [
  ...COMMON_STRINGS,
  "__patchLoaderRendererV2",
  "__patchWR",
  "987654",
  "renderer: no _patchmods manifest found",
  "renderer: DISABLE present",
  "webpackChunkFE",
];

const EXTERNAL_MARKERS = [
  "__patchmodDedupe",
  "compile-dedupe",
  "__patchmodWarnOff",
  'Send UpdateResourceByData to Unity"]',
];

function sha256(data: Buffer): string {
  return createHash("sha256").update(data).digest("hex");
}

function quoteList(items: readonly string[]): string {
  return `[${items.map((item) => JSON.stringify(item)).join(", ")}]`;
}

function equalStrings(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((value, index) => value === b[index]);
}

/**
 * Prove a loader candidate is stock + loader spec only (seven checks),
 * write the JSON report, and throw when any check fails.
 */
export function verifyCandidate(options: VerifyCandidateOptions): VerifyCandidateReport {
  const out = options.out ?? (() => {});
  if (!existsSync(options.stockPath)) {
    throw new Error(`stock not found: ${options.stockPath}`);
  }
  if (!existsSync(options.candidatePath)) {
    throw new Error(`candidate not found: ${options.candidatePath}`);
  }
  if (!existsSync(options.specPath)) {
    throw new Error(`spec not found: ${options.specPath}`);
  }
  const spec = loadSpecFile(options.specPath);
  const stockRaw = readFileSync(options.stockPath);
  const candRaw = readFileSync(options.candidatePath);
  const stockSHA = sha256(stockRaw);
  const candSHA = sha256(candRaw);
  const sParsed = parseAsar(stockRaw);
  const cParsed = parseAsar(candRaw);
  const sBlobs = extractBlobs(sParsed, stockRaw);
  const cBlobs = extractBlobs(cParsed, candRaw);

  out(`stock:      ${options.stockPath} (${stockRaw.length} bytes, sha256 ${stockSHA})`);
  out(`candidate2: ${options.candidatePath} (${candRaw.length} bytes, sha256 ${candSHA})`);
  out(`leaves: stock ${sParsed.leaves.size}, candidate2 ${cParsed.leaves.size}`);

  const report: VerifyCandidateReport = {
    stock: {
      path: options.stockPath,
      size: stockRaw.length,
      sha256: stockSHA,
      leaves: sParsed.leaves.size,
    },
    candidate2: {
      path: options.candidatePath,
      size: candRaw.length,
      sha256: candSHA,
      leaves: cParsed.leaves.size,
    },
    expected_differing_leaves: [],
    differing_leaves: [],
    checks: [],
    node_checks: [],
    ok: false,
    failures: [],
  };

  const chunks = chunkMap(sBlobs);
  const derivedLeaves: string[] = [];
  const snippetByLeaf = new Map<string, string>();
  const leafExpects: Array<{ leaf: string; label: string; strings: string[] }> = [];
  for (const entry of spec.files) {
    let leaf: string;
    try {
      leaf = resolveSpecPath(entry.path, sBlobs, chunks);
    } catch {
      leaf = entry.path;
    }
    derivedLeaves.push(leaf);
    const first = entry.replacements?.[0];
    let snippet = "";
    if (first) {
      const suffix = `;${first.find}`;
      snippet = first.replace.endsWith(suffix)
        ? first.replace.slice(0, first.replace.length - suffix.length)
        : "";
    }
    snippetByLeaf.set(leaf, snippet);
    if (snippet.includes("__patchLoaderMainV2")) {
      leafExpects.push({ leaf, label: "main", strings: MAIN_STRINGS });
    } else {
      leafExpects.push({ leaf, label: "renderer", strings: RENDERER_STRINGS });
    }
  }
  const sortedExpected = [...derivedLeaves].sort();
  report.expected_differing_leaves = [...sortedExpected];

  const failures: string[] = [];
  const record = (name: string, ok: boolean, detail: string): void => {
    report.checks.push({ check: name, ok, detail });
    let line = `${ok ? "PASS" : "FAIL"} ${name}`;
    if (detail !== "") {
      line += ` -- ${detail}`;
    }
    out(line);
    if (!ok) {
      failures.push(detail !== "" ? `${name}: ${detail}` : name);
    }
  };

  record(
    "candidate2 != stock (bytes+sha256)",
    !candRaw.equals(stockRaw) && candSHA !== stockSHA,
    `sha256 ${candSHA} (stock ${stockSHA})`,
  );

  const differing: string[] = [];
  for (const [path, stockBlob] of sBlobs) {
    const candBlob = cBlobs.get(path);
    if (candBlob && !stockBlob.equals(candBlob)) {
      differing.push(path);
    }
  }
  differing.sort();
  report.differing_leaves = differing;

  record(
    `leaf diff == expected ${sortedExpected.length} leaves`,
    equalStrings(differing, sortedExpected) && sParsed.leaves.size === cParsed.leaves.size,
    `differing=${quoteList(differing)}`,
  );

  for (const expect of leafExpects) {
    const text = (cBlobs.get(expect.leaf) ?? Buffer.alloc(0)).toString("utf8");
    const snippet = snippetByLeaf.get(expect.leaf) ?? "";
    record(
      `${expect.label} snippet verbatim in ${expect.leaf}`,
      snippet !== "" && text.includes(snippet),
      `${Array.from(snippet).length} chars snippet`,
    );
    const missing = expect.strings.filter((value) => !text.includes(value));
    record(
      `${expect.label} DISABLE/manifest strings in ${expect.leaf}`,
      missing.length === 0,
      missing.length > 0
        ? `missing=${quoteList(missing)}`
        : `all ${expect.strings.length} strings present`,
    );
  }

  const hits: string[] = [];
  for (const marker of EXTERNAL_MARKERS) {
    const where: string[] = [];
    for (const [path, blob] of cBlobs) {
      if (blob.includes(marker)) {
        where.push(path);
      }
    }
    where.sort();
    if (where.length > 0) {
      hits.push(`${JSON.stringify(marker)} in ${quoteList(where.slice(0, 3))}`);
    }
  }
  record(
    "no compile-dedupe/warn-off code in candidate2 leaves (external only)",
    hits.length === 0,
    hits.length > 0
      ? hits.join("; ")
      : `markers ${quoteList(EXTERNAL_MARKERS)} absent from all ${cBlobs.size} leaves`,
  );

  const specByPath = new Map<string, TextReplacement[]>();
  for (const entry of spec.files) {
    const rules: TextReplacement[] = (entry.replacements ?? []).map((rule) => ({
      find: rule.find,
      replace: rule.replace,
      count: rule.count ?? 1,
    }));
    let resolvedPath = entry.path;
    try {
      resolvedPath = resolveSpecPath(entry.path, sBlobs, chunks);
    } catch {
      // keep the unresolved selector; the proof below will fail loudly
    }
    specByPath.set(resolvedPath, rules);
  }
  for (const path of differing) {
    const rules = specByPath.get(path) ?? [];
    let ok = false;
    try {
      const rebuilt = applyTextReplacements(sBlobs.get(path) as Buffer, rules);
      const candBlob = cBlobs.get(path);
      ok = !!candBlob && rebuilt.equals(candBlob);
    } catch (err) {
      out(`  anchor re-apply error ${path}: ${(err as Error).message}`);
    }
    record(`anchor-only proof ${path}`, ok, "");
  }

  const outputDir = resolve(options.outputDir);
  const chunkRoot = join(outputDir, "_verify_chunks-candidate2");
  if (isInside(chunkRoot, outputDir)) {
    if (existsSync(chunkRoot)) {
      rmSync(chunkRoot, { recursive: true, force: true });
    }
    for (const path of differing) {
      const dest = join(chunkRoot, ...path.split("/"));
      mkdirSync(dirname(dest), { recursive: true });
      const blob = cBlobs.get(path) as Buffer;
      writeFileSync(dest, blob);
      const result = spawnSync(process.execPath, ["--check", dest], { encoding: "utf8" });
      const exitCode = result.status ?? -1;
      const ok = exitCode === 0;
      report.node_checks.push({ path, exit_code: exitCode, ok, chunk: dest });
      let detail = `exit ${exitCode}`;
      if (!ok) {
        detail = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim().slice(0, 300);
      }
      record(`node --check ${path} (from candidate2)`, ok, detail);
    }
  } else {
    record("node --check patched chunks", false, `refusing unsafe chunk dir: ${chunkRoot}`);
  }

  report.ok = failures.length === 0;
  report.failures = failures;

  if (options.reportPath) {
    mkdirSync(dirname(resolve(options.reportPath)), { recursive: true });
    writeFileSync(options.reportPath, `${JSON.stringify(report, null, 2)}\n`);
    out(`\nreport written: ${options.reportPath}`);
  }
  if (failures.length > 0) {
    out("VERIFY-CANDIDATE2 FAILED:");
    for (const failure of failures) {
      out(`  - ${failure}`);
    }
    throw new Error(`verify-candidate failed: ${failures.length} check(s)`);
  }
  out(
    `VERIFY-CANDIDATE2 OK: ${report.checks.length}/${report.checks.length} checks pass; candidate2 = stock + loader spec only, external modules only, ${differing.length} patched chunk(s) pass node --check`,
  );
  return report;
}
