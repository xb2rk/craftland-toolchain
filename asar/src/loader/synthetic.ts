import { AsarLeaf, buildAsar, JsonObject, ParsedAsar } from "../asar/archive";
import { activeSelection, loadSpecs, selectActive } from "../specs/load";

/**
 * Generate a minimal synthetic stock ASAR from a spec catalog. Every leaf
 * referenced by the selected specs gets content made of its replacement
 * `find` strings (each repeated `count` times, separated by synthetic
 * markers) so applying the selected specs with the real builder succeeds
 * by construction. This lets tests exercise the builder and extracted
 * checks without a proprietary stock app.asar. It is a plumbing smoke,
 * not an anchor check against the real stock.
 *
 * Leaves are physical files (`js/<name>.<hash>.js`) so the production
 * resolver (chunkMap + resolveSpecPath) works unchanged: `chunk:<id>`
 * leaves get names from a minimal webpack runtime map emitted into one
 * leaf, `name:<prefix>` leaves use `js/<prefix>.synthetic.js`, literal
 * paths stay verbatim. `replace_file` entries are unsupported.
 */
export function generateSyntheticStock(specsDir: string): Buffer {
  const all = loadSpecs(specsDir);
  const active = activeSelection(specsDir);
  let ordered = all;
  if (active.present) {
    try {
      ordered = selectActive(all, active.ids).selected;
    } catch (err) {
      throw new Error(`synthetic stock selection: ${(err as Error).message}`);
    }
  }

  const leaves = new Map<string, LeafSeq[]>();
  const leafOrder: string[] = [];
  for (const spec of ordered) {
    for (const entry of spec.files) {
      if (entry.replace_file) {
        throw new Error(
          `synthetic stock: unsupported replace_file in spec ${spec.id} (${entry.path})`,
        );
      }
      if (!leaves.has(entry.path)) {
        leafOrder.push(entry.path);
        leaves.set(entry.path, []);
      }
      for (const replacement of entry.replacements ?? []) {
        leaves.get(entry.path)!.push({
          specID: spec.id,
          find: replacement.find,
          replace: replacement.replace,
          count: replacement.count ?? 1,
        });
      }
    }
  }
  leafOrder.sort();

  const physical = new Map<string, string>();
  const byPhysical = new Map<string, string>();
  const chunkSet = new Set<string>();
  for (const path of leafOrder) {
    let leaf: string;
    if (path.startsWith("chunk:")) {
      const id = path.slice("chunk:".length);
      chunkSet.add(id);
      leaf = `js/synthetic${id}.${synthHash(id)}.js`;
    } else if (path.startsWith("name:")) {
      leaf = `js/${path.slice("name:".length)}.synthetic.js`;
    } else {
      leaf = path;
    }
    const prev = byPhysical.get(leaf);
    if (prev !== undefined && prev !== path) {
      throw new Error(
        `synthetic stock: selectors ${prev} and ${path} both map to leaf ${leaf} (unsupported fixture collision)`,
      );
    }
    byPhysical.set(leaf, path);
    physical.set(path, leaf);
  }

  const blobs = new Map<string, Buffer>();
  for (const path of leafOrder) {
    const seqs = leaves.get(path) as LeafSeq[];
    const sim = new SyntheticSim();
    for (let idx = 0; idx < seqs.length; idx++) {
      const seq = seqs[idx] as LeafSeq;
      sim.ensureFind(seq, path, seqs.slice(0, idx));
      sim.applySeq(seq, path, idx);
    }
    const stockText = sim.stockText();
    let text = stockText;
    for (let idx = 0; idx < seqs.length; idx++) {
      const seq = seqs[idx] as LeafSeq;
      const count = countOccurrences(text, seq.find);
      if (count !== seq.count) {
        throw new Error(
          `synthetic stock ${path}: spec ${seq.specID} replacement ${idx} would count ${count} in generated stock (want ${seq.count}); unsupported fixture overlap`,
        );
      }
      text = replaceFirstN(text, seq.find, seq.replace, seq.count);
    }
    blobs.set(physical.get(path) as string, Buffer.from(stockText, "utf8"));
  }

  if (chunkSet.size > 0) {
    const ids = [...chunkSet].sort((a, b) => {
      const na = parseIntStrict(a);
      const nb = parseIntStrict(b);
      if (na !== null && nb !== null && na !== nb) {
        return na - nb;
      }
      return a < b ? -1 : a > b ? 1 : 0;
    });
    const names = ids.map((id) => `${id}:"synthetic${id}"`);
    const hashes = ids.map((id) => `${id}:"${synthHash(id)}"`);
    const runtime =
      '.u=e=>"js/"+({' + names.join(",") + '}[e]||e)+"."+{' + hashes.join(",") + '}[e]+".js"';
    for (const seqs of leaves.values()) {
      for (const seq of seqs) {
        if (runtime.includes(seq.find)) {
          throw new Error(`synthetic stock: runtime map collides with find of spec ${seq.specID}`);
        }
      }
    }
    const host =
      physical.get("background.js") ??
      [...physical.values()].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))[0];
    if (host === undefined) {
      throw new Error("synthetic stock: no leaf available to host the runtime map");
    }
    const existing = blobs.get(host);
    if (!existing) {
      throw new Error(`synthetic stock: runtime host leaf missing: ${host}`);
    }
    blobs.set(host, Buffer.concat([existing, Buffer.from(`\n${runtime}\n`, "utf8")]));
  }

  const physList = [...byPhysical.keys()].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
  const rootFiles: JsonObject = {};
  const leafNodes = new Map<string, AsarLeaf>();
  for (const p of physList) {
    const parts = p.split("/");
    let node: JsonObject = rootFiles;
    for (const dir of parts.slice(0, -1)) {
      let child = node[dir];
      if (
        typeof child !== "object" ||
        child === null ||
        Array.isArray(child) ||
        !Object.prototype.hasOwnProperty.call(child, "files")
      ) {
        const fresh: JsonObject = { files: {} };
        node[dir] = fresh;
        child = fresh;
      }
      node = (child as JsonObject).files as JsonObject;
    }
    const leaf: AsarLeaf = { size: 0, offset: "0" };
    node[parts[parts.length - 1] as string] = leaf;
    leafNodes.set(p, leaf);
  }
  const header: JsonObject = { files: rootFiles };
  const parsed: ParsedAsar = {
    header,
    leaves: leafNodes,
    order: physList,
    dataBase: 0,
    headerSize: 0,
  };
  return buildAsar(parsed, blobs);
}

function parseIntStrict(value: string): number | null {
  if (!/^[+-]?\d+$/.test(value)) {
    return null;
  }
  const n = Number(value);
  return Number.isSafeInteger(n) ? n : null;
}

function synthHash(id: string): string {
  const n = parseIntStrict(id);
  if (n === null) {
    return "synthetic";
  }
  if (n < 0) {
    return `s-${String(-n).padStart(6, "0")}`;
  }
  return `s${String(n).padStart(7, "0")}`;
}

function countOccurrences(text: string, find: string): number {
  if (find === "") {
    return 0;
  }
  let count = 0;
  let start = 0;
  for (;;) {
    const at = text.indexOf(find, start);
    if (at < 0) {
      break;
    }
    count++;
    start = at + find.length;
  }
  return count;
}

function replaceFirstN(text: string, find: string, replace: string, count: number): string {
  let out = "";
  let start = 0;
  let done = 0;
  while (done < count) {
    const at = text.indexOf(find, start);
    if (at < 0) {
      break;
    }
    out += text.slice(start, at) + replace;
    start = at + find.length;
    done++;
  }
  return out + text.slice(start);
}

interface LeafSeq {
  specID: string;
  find: string;
  replace: string;
  count: number;
}

interface StockPiece {
  id: number;
  text: string;
}

interface SegPiece {
  text: string;
  stockID: number;
  originID: number;
}

/**
 * Builds one fixture leaf by simulating the builder. `stock` holds the leaf
 * pieces in final order; `pieces` is the builder text those pieces produce
 * after the replacements applied so far. A piece copied from stock carries
 * its stock piece id; a piece inserted by a replacement carries the id of
 * the stock piece whose replacement created it (its insertion anchor), so a
 * later find that is only partially present can be completed by inserting
 * the missing suffix right after that anchor in the stock.
 */
class SyntheticSim {
  stock: StockPiece[] = [];
  pieces: SegPiece[] = [];
  nextID = 0;

  joined(): string {
    return this.pieces.map((piece) => piece.text).join("");
  }

  stockText(): string {
    return this.stock.map((piece) => piece.text).join("");
  }

  anchorAt(end: number): number {
    let pos = 0;
    for (const piece of this.pieces) {
      if (end > pos && end <= pos + piece.text.length) {
        return piece.stockID >= 0 ? piece.stockID : piece.originID;
      }
      pos += piece.text.length;
    }
    if (this.pieces.length > 0) {
      const last = this.pieces[this.pieces.length - 1] as SegPiece;
      return last.stockID >= 0 ? last.stockID : last.originID;
    }
    return -1;
  }

  stockIndexOf(id: number): number {
    return this.stock.findIndex((piece) => piece.id === id);
  }

  insertPieceAt(offset: number, piece: SegPiece): void {
    let pos = 0;
    for (let i = 0; i < this.pieces.length; i++) {
      const current = this.pieces[i] as SegPiece;
      if (offset >= pos && offset <= pos + current.text.length) {
        const inner = offset - pos;
        const out: SegPiece[] = this.pieces.slice(0, i);
        if (inner > 0) {
          out.push({
            text: current.text.slice(0, inner),
            stockID: current.stockID,
            originID: current.originID,
          });
        }
        out.push(piece);
        if (inner < current.text.length) {
          out.push({
            text: current.text.slice(inner),
            stockID: current.stockID,
            originID: current.originID,
          });
        }
        out.push(...this.pieces.slice(i + 1));
        this.pieces = out;
        return;
      }
      pos += current.text.length;
    }
    this.pieces.push(piece);
  }

  applySeq(seq: LeafSeq, path: string, idx: number): void {
    const text = this.joined();
    const occs: Array<[number, number]> = [];
    let start = 0;
    while (occs.length < seq.count) {
      const at = text.indexOf(seq.find, start);
      if (at < 0) {
        break;
      }
      occs.push([at, at + seq.find.length]);
      start = at + seq.find.length;
    }
    if (occs.length !== seq.count) {
      throw new Error(
        `synthetic stock ${path}: spec ${seq.specID} replacement ${idx} find occurs ${occs.length} times (want ${seq.count}) before application`,
      );
    }
    const out: SegPiece[] = [];
    let pos = 0;
    const appendRange = (from: number, to: number): void => {
      let cur = 0;
      for (const piece of this.pieces) {
        const next = cur + piece.text.length;
        const lo = Math.max(from, cur);
        const hi = Math.min(to, next);
        if (lo < hi) {
          out.push({
            text: piece.text.slice(lo - cur, hi - cur),
            stockID: piece.stockID,
            originID: piece.originID,
          });
        }
        cur = next;
      }
    };
    for (const occ of occs) {
      appendRange(pos, occ[0]);
      out.push({ text: seq.replace, stockID: -1, originID: this.anchorAt(occ[1]) });
      pos = occ[1];
    }
    appendRange(pos, text.length);
    this.pieces = out;
  }

  ensureFind(seq: LeafSeq, path: string, prior: LeafSeq[]): void {
    const idx = prior.length;
    if (seq.find === "") {
      throw new Error(
        `synthetic stock ${path}: spec ${seq.specID} replacement ${idx} has empty find`,
      );
    }
    for (let count = countOccurrences(this.joined(), seq.find); count < seq.count; count++) {
      if (this.completeFind(seq.find, prior, count + 1)) {
        continue;
      }
      const sep = `\n/*__synthetic_stock_sep_${path}_${idx}_${count}__*/\n`;
      if (seq.find.includes(sep) || seq.replace.includes(sep)) {
        throw new Error(`synthetic stock ${path}: separator collision at replacement ${idx}`);
      }
      const piece = sep + seq.find;
      const id = this.nextID;
      this.nextID++;
      this.stock.push({ id, text: piece });
      this.pieces.push({ text: piece, stockID: id, originID: -1 });
    }
  }

  completeFind(find: string, prior: LeafSeq[], expected: number): boolean {
    const text = this.joined();
    const ends: Array<{ end: number; anchor: number }> = [];
    let pos = 0;
    for (const piece of this.pieces) {
      pos += piece.text.length;
      if (piece.stockID < 0 && piece.originID >= 0) {
        ends.push({ end: pos, anchor: piece.originID });
      }
    }
    const maxN = Math.min(text.length, find.length - 1);
    for (let n = maxN; n > 0; n--) {
      for (const boundary of ends) {
        if (boundary.end < n) {
          continue;
        }
        if (text.slice(boundary.end - n, boundary.end) !== find.slice(0, n)) {
          continue;
        }
        if (text.slice(boundary.end).startsWith(find.slice(n))) {
          continue;
        }
        const at = this.stockIndexOf(boundary.anchor);
        if (at < 0) {
          continue;
        }
        const trial = new SyntheticSim();
        trial.stock = [
          ...this.stock.slice(0, at + 1),
          { id: this.nextID, text: find.slice(n) },
          ...this.stock.slice(at + 1),
        ];
        trial.pieces = this.pieces.map((piece) => ({ ...piece }));
        trial.nextID = this.nextID;
        trial.insertPieceAt(boundary.end, {
          text: find.slice(n),
          stockID: this.nextID,
          originID: -1,
        });
        const result = trial.joined();
        if (countOccurrences(result, find) !== expected || !trial.replays(prior, result)) {
          continue;
        }
        trial.nextID++;
        this.stock = trial.stock;
        this.pieces = trial.pieces;
        this.nextID = trial.nextID;
        return true;
      }
    }
    return false;
  }

  replays(prior: LeafSeq[], simulated: string): boolean {
    let text = this.stockText();
    for (const seq of prior) {
      if (countOccurrences(text, seq.find) !== seq.count) {
        return false;
      }
      text = replaceFirstN(text, seq.find, seq.replace, seq.count);
    }
    return text === simulated;
  }
}
