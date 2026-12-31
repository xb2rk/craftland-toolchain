import { readFileSync } from "node:fs";

function parse(path) {
  const map = new Map();
  for (const line of readFileSync(path, "utf8").split("\n")) {
    if (!line.trim()) continue;
    const m = line.match(/^([a-f0-9]{64})  (\d+)  (.+)$/);
    if (m) map.set(m[3], { sha: m[1], size: Number(m[2]) });
  }
  return map;
}

const [aPath, bPath] = process.argv.slice(2);
const A = parse(aPath);
const B = parse(bPath);
let identical = 0, sameSizeDiffHash = 0, diffSize = 0;
const onlyA = [], onlyB = [], changed = [];
for (const [p, va] of A) {
  const vb = B.get(p);
  if (!vb) { onlyA.push(p); continue; }
  if (va.sha === vb.sha) identical++;
  else if (va.size === vb.size) { sameSizeDiffHash++; changed.push(p); }
  else diffSize++;
}
for (const p of B.keys()) if (!A.has(p)) onlyB.push(p);
console.log(`A=${A.size} B=${B.size} identical=${identical} sameSizeDiffHash=${sameSizeDiffHash} diffSize=${diffSize} onlyA=${onlyA.length} onlyB=${onlyB.length}`);
function byArea(list) {
  const m = new Map();
  for (const p of list) {
    const parts = p.split("/");
    const area = parts[0] === "Cache" ? (parts[1] && parts[1].endsWith(".info") ? "info" : "Cache/" + (parts[1] || "")) : parts[0];
    m.set(area, (m.get(area) || 0) + 1);
  }
  return [...m.entries()].sort((a, b) => b[1] - a[1]).map(([k, v]) => `${k}=${v}`).join(" ");
}
console.log("sameSizeDiffHash by area:", byArea(changed));
console.log("onlyA:", onlyA.slice(0, 10).join(" | ") || "(none)");
console.log("onlyB:", onlyB.slice(0, 10).join(" | ") || "(none)");
console.log("changed sample:", changed.slice(0, 12).join(" | "));
