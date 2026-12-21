"use strict";
// _proto-scan: shared host-class lookup for patchmod modules (not a
// manifest module; synced verbatim, loaded only via relative require
// from sibling modules). Bundled editor code minifies export keys and
// renumbers webpack module ids between Studio releases, but method
// names on prototypes survive. Modules bind by scanning a required
// module's exports for a prototype (or singleton instance) that owns
// the named method, using the numeric module id only as a
// manifest-configurable hint verified at build time by signatures.json.

interface ProtoOwner {
  owner: any;
  ctor: any;
}

function candidates(exportsObj: any): any[] {
  const out: any[] = [];
  const seen = new Set<any>();
  const push = (v: any): void => {
    if (v === null || (typeof v !== "object" && typeof v !== "function")) return;
    if (seen.has(v)) return;
    seen.add(v);
    out.push(v);
  };
  push(exportsObj);
  try {
    push(exportsObj.default);
  } catch (_) {}
  let keys: string[] = [];
  try {
    keys = Object.keys(exportsObj);
  } catch (_) {
    return out;
  }
  for (const k of keys) {
    let v: any;
    try {
      v = exportsObj[k];
    } catch (_) {
      continue;
    }
    push(v);
    try {
      push(v && v.default);
    } catch (_) {}
  }
  return out;
}

function findMethodOwner(exportsObj: any, methodName: string): ProtoOwner | null {
  for (const cand of candidates(exportsObj)) {
    try {
      if (
        typeof cand === "function" &&
        cand.prototype &&
        typeof cand.prototype[methodName] === "function"
      ) {
        return { owner: cand.prototype, ctor: cand };
      }
    } catch (_) {}
  }
  for (const cand of candidates(exportsObj)) {
    try {
      if (typeof cand === "object" && typeof cand[methodName] === "function") {
        return { owner: cand, ctor: null };
      }
    } catch (_) {}
  }
  return null;
}

function wrapOnce(
  owner: any,
  methodName: string,
  brand: string,
  makeWrapper: (orig: any) => any,
): boolean {
  const orig = owner[methodName];
  if (typeof orig !== "function") return false;
  if (orig.__patchmodBrand === brand) return false;
  const wrapped = makeWrapper(orig);
  if (typeof wrapped !== "function") return false;
  wrapped.__patchmodBrand = brand;
  wrapped.__patchmodOrig = orig;
  owner[methodName] = wrapped;
  return true;
}

export = { candidates, findMethodOwner, wrapOnce };
