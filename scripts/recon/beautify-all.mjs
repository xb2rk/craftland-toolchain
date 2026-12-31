// Recon: beautify every JS file from an extracted stock tree with Prettier.
// The stock bundles are single-line webpack output; this only reformats syntax.
// It does not rename variables, recover source maps, or decompile wasm.
//
// Usage (from repo root):
//   node scripts/recon/stock-extract.mjs
//   node scripts/recon/beautify-all.mjs [stockDir] [outDir] [onlySubstring]
//
// Defaults:
//   stockDir = %LOCALAPPDATA%/Temp/opencode/editor-recon/stock
//   outDir   = <stockDir>/pretty-all
//   onlySubstring = "" (all .js files under stockDir/js plus background.js)
import { readdirSync, readFileSync, writeFileSync, mkdirSync, statSync } from "node:fs";
import { join, basename, relative } from "node:path";
import { format } from "prettier";

const stockDir =
  process.argv[2] ||
  process.env.RECON_OUT ||
  join(process.env.LOCALAPPDATA || "", "Temp/opencode/editor-recon/stock");
const outDir = process.argv[3] || join(stockDir, "pretty-all");
const only = process.argv[4] || "";

function collect(dir, acc = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    const st = statSync(p);
    if (st.isDirectory()) collect(p, acc);
    else if (name.endsWith(".js")) acc.push(p);
  }
  return acc;
}

const jsDir = join(stockDir, "js");
let files = collect(jsDir).sort();
const background = join(stockDir, "background.js");
try {
  if (statSync(background).isFile()) files.push(background);
} catch {}
if (only) files = files.filter((f) => f.includes(only));

mkdirSync(outDir, { recursive: true });
let ok = 0;
let fail = 0;
for (const file of files) {
  const rel = relative(stockDir, file).replaceAll("\\", "/");
  const outName = `${basename(file, ".js")}.pretty.js`;
  const dest = join(outDir, outName);
  try {
    const code = readFileSync(file, "utf8");
    const pretty = await format(code, { parser: "babel" });
    writeFileSync(dest, pretty);
    ok++;
    console.log(`OK  ${rel} -> ${outName} (${pretty.split("\n").length} lines)`);
  } catch (e) {
    fail++;
    console.error(`FAIL ${rel}: ${e.message}`);
  }
}
console.log(`done: ok=${ok} fail=${fail} out=${outDir}`);
if (fail) process.exitCode = 1;
