// Recon: extract the *installed stock* app.real.asar without modifying it.
// ASAR format: [u32 pickleSize][pickle: u32 headerBufSize][u32 jsonLen][u32 jsonBufSize][json][file data...]
// File offsets in the header are relative to the end of the header.
// Usage: node scripts/recon/stock-extract.mjs [path-to-app.real.asar] [outDir]
// Default outDir: %LOCALAPPDATA%/Temp/opencode/editor-recon/stock (override with RECON_OUT).
import { readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { join, dirname, resolve } from "node:path";
import { createHash } from "node:crypto";

const asarPath =
  process.argv[2] ||
  join(process.env.LOCALAPPDATA || "", "Programs/Craftland Studio/resources/app.real.asar");
const outDir =
  process.argv[3] ||
  process.env.RECON_OUT ||
  join(process.env.LOCALAPPDATA || "", "Temp/opencode/editor-recon/stock");

const buf = readFileSync(asarPath);
const sha256 = createHash("sha256").update(buf).digest("hex");
// Layout: [u32=4][u32 headerPickleSize][u32 payloadSize][u32 jsonLen][json][pad][data]
const pickleSize = buf.readUInt32LE(4);
const jsonLen = buf.readUInt32LE(12);
const jsonStart = 16;
const header = JSON.parse(buf.toString("utf8", jsonStart, jsonStart + jsonLen));
const dataStart = 8 + pickleSize;

let count = 0;
let totalBytes = 0;
const manifest = [];

function walk(files, prefix) {
  for (const [name, entry] of Object.entries(files)) {
    const rel = prefix ? `${prefix}/${name}` : name;
    if (entry.files) {
      walk(entry.files, rel);
    } else if (entry.size !== undefined && entry.offset !== undefined) {
      const start = dataStart + Number(entry.offset);
      const slice = buf.subarray(start, start + Number(entry.size));
      const dest = join(outDir, rel);
      mkdirSync(dirname(dest), { recursive: true });
      writeFileSync(dest, slice);
      manifest.push({
        path: rel,
        size: Number(entry.size),
        sha256: createHash("sha256").update(slice).digest("hex"),
      });
      count++;
      totalBytes += Number(entry.size);
    }
  }
}
walk(header.files, "");

mkdirSync(outDir, { recursive: true });
writeFileSync(
  join(outDir, "_recon-manifest.json"),
  JSON.stringify(
    {
      asarPath: resolve(asarPath),
      asarSha256: sha256,
      pickleSize,
      fileCount: count,
      totalBytes,
      files: manifest,
    },
    null,
    2,
  ),
);

const pkg = JSON.parse(readFileSync(join(outDir, "package.json"), "utf8"));
console.log(`asar: ${asarPath}`);
console.log(`sha256: ${sha256.slice(0, 16)}... files=${count} bytes=${totalBytes}`);
console.log(
  `stock name=${pkg.name} version=${pkg.version} showversion=${pkg.showversion} env=${pkg.env}`,
);
console.log(`out: ${outDir}`);
// List the chunk inventory (js files by size desc).
const js = manifest.filter((f) => f.path.startsWith("js/")).sort((a, b) => b.size - a.size);
for (const f of js) console.log(`${(f.size / 1024).toFixed(0).padStart(6)} KiB  ${f.path}`);
