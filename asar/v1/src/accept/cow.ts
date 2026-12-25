import { readFileSync, writeFileSync } from "node:fs";

// Fixed harness scaffolding around the functions extracted from the
// patched chunk (verbatim from gen_cow_test.py).
const cowHead = `const n = { i: { EntityDataChunk: { decode: d => structuredClone(d), encode: o => ({ finish: () => o }) } } };
const q = { A: v => structuredClone(v) };
const Et=4,Dt=8,St=16;function bt(e=0){return 0!==(e&Dt)}function Pt(e=0){return 0!==(e&St)}`;

const cowTail = `function AtStock(chunks, removed){ if(chunks&&removed.size!==0) for(const s of chunks){ const e=s?.Data; if(!e||0===e.length) continue; let o; try{ o=structuredClone(e); }catch(n){ continue; } const r=Gt(o.LogicEntityDatas,removed); if(r>0) s.Data=o; } }
function splitStock(e){ const t=structuredClone(e),n=new Set,i=t.GraphData??[]; for(let s=i.length-1;s>=0;s--){ const e=i[s]; if(e&&Tt(e.declare??0)){ if(e.ID) n.add(e.ID); i.splice(s,1); } } return t.GraphData=i, 0===n.size||(Gt(t.LogicEntityDatas,n), t.ChunkData&&(AtStock(t.ChunkData.SceneChunks,n),AtStock(t.ChunkData.PrefabChunks,n))), {client:t}; }
const cases = [];
cases.push(['mixed', { GraphData:[{ID:'g20',declare:20,Rules:[{x:1}]},{ID:'g12',declare:12,Rules:[]},{ID:'g16',declare:16},{ID:'g0',declare:0},{ID:'g8',declare:8},{ID:null,declare:20},null,{ID:'gno'}], LogicEntityDatas:[{ID:'l1',GraphIDs:['g20','g12']},{ID:'l2',GraphIDs:['g0']},{ID:'l3',GraphIDs:[]},null,{ID:'l5'}], ChunkData:{SceneChunks:[{Data:{LogicEntityDatas:[{GraphIDs:['g20','g8']},{GraphIDs:['g12']}]}},{Data:null},{Data:{LogicEntityDatas:[]}}], PrefabChunks:[{Data:{LogicEntityDatas:[{GraphIDs:['g0','g0']}]}}]}, Other:{nested:[1,2,3]} }]);
cases.push(['noGraphData', {LogicEntityDatas:[{GraphIDs:['x']}], ChunkData:{SceneChunks:[{Data:{LogicEntityDatas:[{GraphIDs:['x']}]}}]}}]);
cases.push(['noRemovals', {GraphData:[{ID:'a',declare:12},{ID:'b',declare:16}], LogicEntityDatas:[{GraphIDs:['a']}], ChunkData:{SceneChunks:[{Data:{LogicEntityDatas:[{GraphIDs:['a']}]}}]}}]);
cases.push(['noChunksNoLogic', {GraphData:[{ID:'g0',declare:0},{ID:'g12',declare:12}]}]);
cases.push(['allRemoved', {GraphData:[{ID:'g0',declare:0}], LogicEntityDatas:[{GraphIDs:['g0']}], ChunkData:{PrefabChunks:[{Data:{LogicEntityDatas:[{GraphIDs:['g0']}]}}]}}]);
let fail = 0;
for (const [name, se0] of cases) {
  const seS = structuredClone(se0), seP = structuredClone(se0);
  const orig = JSON.stringify(se0);
  const cS = JSON.stringify(splitStock(seS).client);
  const cP = JSON.stringify(vt.split(seP).client);
  const eq = cS === cP, unP = JSON.stringify(seP) === orig, unS = JSON.stringify(seS) === orig;
  console.log(name, 'clientEqual=' + eq, 'patchedFullUnchanged=' + unP, 'stockFullUnchanged=' + unS);
  if (!eq || !unP) fail++;
}
console.log(fail === 0 ? 'COW TEST PASS' : 'COW TEST FAIL x' + fail);
process.exit(fail === 0 ? 0 : 1);`;

/**
 * Extract a braced block starting at a marker with string-aware brace
 * matching, mirroring gen_cow_test.extract_fn.
 */
export function extractCowFn(text: string, marker: string): string {
  const start = text.indexOf(marker);
  if (start < 0) {
    throw new Error(`marker not found: ${marker}`);
  }
  let openRel = text.slice(start).indexOf("{");
  if (openRel < 0) {
    throw new Error(`no opening brace for ${marker}`);
  }
  const open = start + openRel;
  let depth = 0;
  let quote = "";
  let j = open;
  while (j < text.length) {
    const ch = text[j] as string;
    if (quote !== "") {
      if (ch === "\\") {
        j += 2;
        continue;
      }
      if (ch === quote) {
        quote = "";
      }
      j++;
      continue;
    }
    if (ch === "'" || ch === '"' || ch === "`") {
      quote = ch;
      j++;
      continue;
    }
    if (ch === "{") {
      depth++;
    } else if (ch === "}") {
      depth--;
      if (depth === 0) {
        return text.slice(start, j + 1);
      }
    }
    j++;
  }
  throw new Error(`no end for ${marker}`);
}

function runePrefix(text: string, n: number): string {
  const chars = Array.from(text);
  return chars.length > n ? chars.slice(0, n).join("") : text;
}

/**
 * Build the COW equivalence test (.mjs) from the patched common~ chunk at
 * extractedChunkPath and write it to outPath.
 * OB56 helper names in the GameDataSplitter span: declare predicate Tt,
 * LogicEntityDatas stripper Gt, chunk stripper Rt, splitter class vt
 * (OB55: St/Mt/At/Dt in common~E).
 */
export function generateCowTest(
  extractedChunkPath: string,
  outPath: string,
  out: (line: string) => void = () => {},
): void {
  const chunk = readFileSync(extractedChunkPath, "utf8");
  const st = extractCowFn(chunk, "function Tt(");
  const mt = extractCowFn(chunk, "function Gt(");
  const at = extractCowFn(chunk, "function Rt(");
  const dt = extractCowFn(chunk, "class vt{");
  out(`Tt len ${Array.from(st).length}\n${runePrefix(st, 300)}\n`);
  out(`Gt len ${Array.from(mt).length}\n${runePrefix(mt, 300)}\n`);
  out(`Rt len ${Array.from(at).length}\n${runePrefix(at, 400)}\n`);
  out(`vt len ${Array.from(dt).length}\n${runePrefix(dt, 500)}\n`);
  if (!dt.includes("__chunkArr")) {
    throw new Error("assertion failed: __chunkArr not in vt");
  }
  if (!dt.includes("n.i.EntityDataChunk.decode")) {
    throw new Error("assertion failed: EntityDataChunk.decode not in vt");
  }
  const test = [cowHead, st, mt, at, dt, cowTail].join("\n") + "\n";
  writeFileSync(outPath, test, "utf8");
  out(`wrote ${outPath}\n`);
}
