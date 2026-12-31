// Inventory snapshot for editor-flow equivalence gates (E2).
// Usage: node inventory-snapshot.mjs <projectRoot> [outFile]
// Emits sorted lines: "<sha256>  <size>  <relative-path>" for:
//   Cache/packages/**, Cache/Atlas/**, Cache/Gif/**, Cache/*.info,
//   Temp/Debug/FEUserLevelData.bytes{,_Client.bytes} (when present)
// Paths use forward slashes relative to project root. Hashing scope is
// deliberately the conversion outputs: comparing two snapshots with
// `diff` shows exactly which outputs changed between runs.
// Summary (counts/bytes per area) goes to stderr.
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { join, sep } from "node:path";

const root = process.argv[2];
const outFile = process.argv[3];
if (!root) {
  console.error("usage: inventory-snapshot.mjs <projectRoot> [outFile]");
  process.exit(2);
}

function sha256(path) {
  return createHash("sha256").update(readFileSync(path)).digest("hex");
}
function rel(path) {
  return path.slice(root.length).replaceAll(sep, "/").replace(/^\//, "");
}
function walk(dir, out) {
  let ents;
  try {
    ents = readdirSync(dir, { withFileTypes: true });
  } catch {
    return;
  }
  for (const e of ents) {
    const p = join(dir, e.name);
    if (e.isDirectory()) walk(p, out);
    else if (e.isFile()) out.push(p);
  }
}

const areas = [];
function collect(label, dir) {
  const files = [];
  if (existsSync(dir)) walk(dir, files);
  areas.push({ label, files });
  return files;
}

const cacheDir = join(root, "Cache");
const files = [];
for (const label of ["packages", "Atlas", "Gif"]) {
  for (const f of collect(label, join(cacheDir, label))) files.push(f);
}
if (existsSync(cacheDir)) {
  for (const e of readdirSync(cacheDir, { withFileTypes: true })) {
    if (e.isFile() && e.name.endsWith(".info")) files.push(join(cacheDir, e.name));
  }
}
for (const name of ["FEUserLevelData.bytes", "FEUserLevelData_Client.bytes"]) {
  const p = join(root, "Temp", "Debug", name);
  if (existsSync(p)) files.push(p);
}

files.sort((a, b) => rel(a).localeCompare(rel(b)));
const lines = [];
const byArea = new Map();
for (const f of files) {
  const st = statSync(f);
  const r = rel(f);
  lines.push(`${sha256(f)}  ${st.size}  ${r}`);
  const area = r.includes("/Atlas/")
    ? "Atlas"
    : r.includes("/Gif/")
      ? "Gif"
      : r.includes("/packages/")
        ? "packages"
        : r.startsWith("Temp/")
          ? "bundle"
          : "info";
  const rec = byArea.get(area) || { count: 0, bytes: 0 };
  rec.count++;
  rec.bytes += st.size;
  byArea.set(area, rec);
}
const text = lines.join("\n") + "\n";
if (outFile) writeFileSync(outFile, text);
else process.stdout.write(text);
for (const [area, rec] of [...byArea.entries()].sort()) {
  console.error(`area ${area}: files=${rec.count} bytes=${rec.bytes}`);
}
console.error(`total files=${files.length}`);
