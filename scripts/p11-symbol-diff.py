#!/usr/bin/env python3
"""Phase 11.3: structurally diff two EditorGenSymbol.json snapshots and
classify every differing leaf, so identity decisions rest on WHAT churns,
not whole-file hash inequality.

Classes:
  registration-id   EDITOR_GEN_RESOURCE_REGISTERATION_ID<suffix> differs
                    only after the constant prefix (compiler L3 and the
                    JS dedupe key already normalize exactly this).
  dotted-random-id  graph/string ID of form <stem>.<random...> where the
                    stem matches and only the random tail differs.
  namespace-name    NameSpace.Name (8-char random-looking string).
  numeric-id        an integer ID leaf changed value.
  order-only        a list differs only by element order.
  value             any other scalar change (real semantic candidate).
  structure         key added/removed or type changed.

Usage:
  python scripts/p11-symbol-diff.py <snapA.json> <snapB.json>
  python scripts/p11-symbol-diff.py --all   # diffs consecutive pairs in
                                            # %TEMP%/fc11-symsnaps/index.jsonl
"""
import argparse
import json
import os
import re
import sys
from collections import Counter, defaultdict

REG = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"


def classify(path, a, b):
    if isinstance(a, str) and isinstance(b, str):
        if a.startswith(REG) and b.startswith(REG):
            return "registration-id"
        if "." in a and "." in b:
            as_, bs = a.split(".", 1)[0], b.split(".", 1)[0]
            if as_ == bs:
                return "dotted-random-id"
        if path.endswith("NameSpace.Name"):
            return "namespace-name"
        return "value"
    if isinstance(a, int) and isinstance(b, int) and not isinstance(a, bool) and not isinstance(b, bool):
        return "numeric-id"
    return "value"


def diff(a, b, path, out):
    if type(a) is not type(b) and not (isinstance(a, (int, float)) and isinstance(b, (int, float))):
        out.append(("structure", path, repr(a)[:60], repr(b)[:60]))
        return
    if isinstance(a, dict):
        for k in sorted(set(a) | set(b)):
            p = f"{path}.{k}" if path else k
            if k not in a or k not in b:
                out.append(("structure", p, "present" if k in a else "absent", "present" if k in b else "absent"))
            else:
                diff(a[k], b[k], p, out)
    elif isinstance(a, list):
        if len(a) != len(b):
            out.append(("structure", path + "[]len", str(len(a)), str(len(b))))
            return
        if a == b:
            return
        # order-only check: same multiset of canonical elements
        ca = Counter(json.dumps(x, sort_keys=True) for x in a)
        cb = Counter(json.dumps(x, sort_keys=True) for x in b)
        if ca == cb:
            out.append(("order-only", path + "[]", f"{len(a)} elems reordered", ""))
            return
        for i, (x, y) in enumerate(zip(a, b)):
            diff(x, y, f"{path}[{i}]", out)
    else:
        if a != b:
            out.append((classify(path, a, b), path, repr(a)[:80], repr(b)[:80]))


def summarize(a_path, b_path):
    try:
        a = json.load(open(a_path, encoding="utf-8"))
        b = json.load(open(b_path, encoding="utf-8"))
    except Exception as e:
        print(f"\nSKIP unreadable snapshot pair: {a_path} vs {b_path} ({e})")
        return Counter()
    out = []
    diff(a, b, "", out)
    by = Counter(c for c, _, _, _ in out)
    print(f"\n{a_path}  vs  {b_path}")
    print(f"  raw bytes equal: {open(a_path,'rb').read() == open(b_path,'rb').read()}")
    print(f"  differing leaves: {len(out)}  by class: {dict(by)}")
    shown = Counter()
    for cls, path, va, vb in out:
        key = (cls, re.sub(r"\[\d+\]", "[]", path))
        if shown[key] < 2:
            print(f"    [{cls}] {path}: {va} -> {vb}")
            shown[key] += 1
    return by


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("pair", nargs="*")
    ap.add_argument("--all", action="store_true", help="consecutive pairs from the snapshot index")
    args = ap.parse_args()
    if args.all:
        snapdir = os.path.join(os.environ.get("TEMP", ""), "fc11-symsnaps")
        idx = os.path.join(snapdir, "index.jsonl")
        files = []
        for line in open(idx, encoding="utf-8"):
            if line.strip():
                files.append(os.path.join(snapdir, json.loads(line)["file"]))
        if len(files) < 2:
            print(f"need >=2 snapshots in {snapdir}, found {len(files)}")
            return 1
        total = Counter()
        for x, y in zip(files, files[1:]):
            total.update(summarize(x, y))
        print(f"\nTOTAL across {len(files)-1} consecutive pairs: {dict(total)}")
        return 0
    if len(args.pair) != 2:
        ap.error("give two snapshot paths or --all")
    summarize(args.pair[0], args.pair[1])
    return 0


if __name__ == "__main__":
    sys.exit(main())
