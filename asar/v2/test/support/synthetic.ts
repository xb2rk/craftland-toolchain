import type { AsarLeaf, ParsedAsar } from "../../src/asar";

export function buildSyntheticAsar(files: Record<string, string>): Buffer {
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const { buildAsar } = require("../../src/asar") as typeof import("../../src/asar");
  const keys = Object.keys(files).sort();
  const blobs = new Map<string, Buffer>();
  const leaves = new Map<string, AsarLeaf>();
  const headerFiles: Record<string, unknown> = {};
  let offset = 0;
  for (const key of keys) {
    const data = Buffer.from(files[key]!, "utf8");
    blobs.set(key, data);
    const leaf: AsarLeaf = { offset: String(offset), size: String(data.length) };
    leaves.set(key, leaf);
    offset += data.length;
    const parts = key.split("/");
    let node: Record<string, unknown> = headerFiles;
    for (let i = 0; i < parts.length - 1; i++) {
      const part = parts[i]!;
      if (!node[part]) node[part] = { files: {} };
      node = (node[part] as { files: Record<string, unknown> }).files;
    }
    node[parts[parts.length - 1]!] = leaf;
  }
  const parsed: ParsedAsar = {
    header: { files: headerFiles },
    leaves,
    order: keys,
    dataBase: 0,
    headerSize: 0,
  };
  return buildAsar(parsed, blobs);
}

export const CHUNK_RUNTIME =
  '(()=>{var e={};e.u=e=>"js/"+({2650:"common~",6867:"common~E"}[e]||e)+"."+{2650:"21ab5cc3",6867:"0649a947"}[e]+".js"})();';

export function syntheticFiles(extra: Record<string, string> = {}): Record<string, string> {
  return {
    "package.json": JSON.stringify({ version: "1.20.4825069", showversion: "1.20.1" }),
    "editorview.html":
      '<script defer src="app://./js/editorview.abcd1234.js"></script><script defer src="app://./js/common~ED.fd620d38.js"></script>',
    "gameview.html": '<script defer src="app://./js/gameview.728cafe0.js"></script>',
    "index.html": '<script defer src="app://./js/index.e4b5a915.js"></script>',
    "background.js": `/*! license */\n${CHUNK_RUNTIME}(()=>{var __webpack_modules__={199:1}});`,
    "js/editorview.abcd1234.js": "(()=>{var e={106:1}});",
    "js/gameview.728cafe0.js": "(()=>{var e={1605:1}});",
    "js/index.e4b5a915.js": "(()=>{var e={196:1}});",
    "js/common~.21ab5cc3.js": CHUNK_RUNTIME + "ExportPackage",
    "js/common~E.0649a947.js": CHUNK_RUNTIME + "commonE",
    "js/common~ED.fd620d38.js": "edLeaf",
    ...extra,
  };
}
