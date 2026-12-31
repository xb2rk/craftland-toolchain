#!/usr/bin/env python3
"""Combinatorial context-matrix generator (Phase 13 audit).

Probes the stock compiler over assignability axes
(source forms x target types) in three write contexts
(decl-init, assign-stmt, call-arg) and emits ops-matrix
cases with stock verdicts baked in as expectations
(accept/reject, diag count, first span). Candidate
divergences then surface as ordinary hermetic test failures
to triage.

Usage:
  python gen_context_matrix.py [--context decl|assign|call]
      [--out cases.json] [--limit N]
Stock discovery mirrors run.sh (FC_1140_EXE, then standard
install paths). The editor pin defaults to the vendored
lab/stock-oracle/editor-pin snapshot.
"""
import argparse
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
LIB = "enum E {\n  A\n  B\n}\ntuple Pair {\n  X int\n}\n"

SOURCES = {
    "intlit": "1",
    "floatlit": "1.5",
    "stringlit": '"s"',
    "boollit": "true",
    "nillit": "nil",
    "intvar": "n",
    "floatvar": "f",
    "stringvar": "s",
    "boolvar": "b",
    "enumvar": "e",
    "objectvar": "o",
    "listvar": "xs",
}
TARGETS = {
    "int": "int",
    "int64": "int64",
    "float": "float",
    "string": "string",
    "bool": "bool",
    "object": "object",
    "number": "Number",
    "bigfloat": "BigFloat",
    "enum": "Lib.E",
    "listint": "List<int>",
    "mapstringint": "Map<string, int>",
    "tuple": "Lib.Pair",
}
PARAMS = "n int, f float, s string, b bool, e Lib.E, o object, xs List<int>"

SPAN_RE = re.compile(r"Assets/(?:Main|Lib)\.fc[gc]:\d+:\d+")


def find_stock() -> pathlib.Path:
    env = os.environ.get("FC_1140_EXE")
    if env:
        return pathlib.Path(env)
    local = os.environ.get("LOCALAPPDATA", "")
    home = os.environ.get("USERPROFILE", "")
    for cand in [
        pathlib.Path(local) / "Programs/Craftland Studio/resources/LocalData/Utilities/UGCLanguage/release/fccompile.exe",
        pathlib.Path(home) / ".vscode/extensions/craftlandstudio.ffugclanguage-1.12.1/library/release/fccompile.exe",
    ]:
        if cand.exists():
            return cand
    raise SystemExit("stock fccompile.exe not found; set FC_1140_EXE")


def find_pin() -> pathlib.Path:
    env = os.environ.get("FC_EDITOR_ROOT")
    roots = []
    if env:
        roots.append(pathlib.Path(env))
    proj = os.environ.get("CRAFTLAND_PROJECTS_ROOT")
    if proj:
        roots.append(pathlib.Path(proj) / "PlantsVsZombiesFCC/Temp/UGCLanguage/editorGen")
    roots.append(HERE / "editor-pin")
    for r in roots:
        if (r / "EditorGenSymbol.json").exists():
            return r
    raise SystemExit("editor pin not found (set FC_EDITOR_ROOT or vendor pin)")


def main_text(ctx: str, src_expr: str, tgt: str) -> str:
    head = (
        'import "StdLibrary.fcc" as StdLibrary\n'
        'import "./Lib.fcc" as Lib\n'
        "static graph P {\n"
    )
    if ctx == "assign":
        return (
            head
            + f"  func Run({PARAMS}, v {tgt}) int {{\n"
            + f"    v = {src_expr}\n"
            + "    return 0\n"
            + "  }\n"
            + "}\n"
        )
    if ctx == "call":
        return (
            head
            + f"  func Sink(x {tgt}) int {{ return 0 }}\n"
            + f"  func Run({PARAMS}) int {{\n"
            + f"    return Sink({src_expr})\n"
            + "  }\n"
            + "}\n"
        )
    return (
        head
        + f"  func Run({PARAMS}) int {{\n"
        + f"    var v {tgt} = {src_expr}\n"
        + "    return 0\n"
        + "  }\n"
        + "}\n"
    )


def probe(stock: pathlib.Path, pin: pathlib.Path, work: pathlib.Path, main: str) -> dict:
    if work.exists():
        shutil.rmtree(work)
    (work / "Assets").mkdir(parents=True)
    (work / "EditorGen").mkdir()
    (work / "Assets" / "Main.fcg").write_text(main, encoding="utf-8")
    (work / "Assets" / "Lib.fcc").write_text(LIB, encoding="utf-8")
    for fn in ["EditorGenSymbol.json", "EditorGenLib.fcc"]:
        shutil.copy(pin / fn, work / "EditorGen" / fn)
        shutil.copy(pin / fn, work / fn)
    r = subprocess.run(
        [str(stock), "-i", str(work / "Assets"), "-o", str(work / "out"),
         "-e", str(work / "EditorGen"), "-s", "EditorGenSymbol.json", "-g"],
        capture_output=True, text=True, timeout=60,
    )
    err = r.stdout + r.stderr
    spans = SPAN_RE.findall(err.replace("\\", "/"))
    # first span normalized to Assets/... form
    first = None
    if spans:
        m = SPAN_RE.search(err.replace("\\", "/"))
        first = m.group(0) if m else None
    return {
        "exit": r.returncode,
        "codes": sorted(set(re.findall(r"Error_[A-Za-z0-9_]+", err))),
        "diag_count": len(spans),
        "first_span": first,
    }


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default=None, help="write cases JSON here (default stdout summary only)")
    ap.add_argument("--limit", type=int, default=0, help="probe at most N combos")
    ap.add_argument("--context", choices=["decl", "assign", "call"], default="decl",
                    help="write context axis (decl-init / assign-stmt / call-arg)")
    args = ap.parse_args()
    stock = find_stock()
    pin = find_pin()
    print(f"stock: {stock}\npin: {pin}", file=sys.stderr)
    tmp = pathlib.Path(tempfile.mkdtemp(prefix="genctx-"))
    cases = []
    combos = [(s, t) for s in SOURCES for t in TARGETS]
    if args.limit:
        combos = combos[: args.limit]
    for idx, (sname, tname) in enumerate(combos):
        src = SOURCES[sname]
        tgt = TARGETS[tname]
        text = main_text(args.context, src, tgt)
        res = probe(stock, pin, tmp / f"c{idx}", text)
        case = {
            "id": f"gx-{args.context}-{sname}-to-{tname}",
            "expect": "accept" if res["exit"] == 0 else "reject",
            "main": text,
            "lib": LIB,
        }
        if res["exit"] != 0:
            if res["diag_count"]:
                case["errors"] = res["diag_count"]
            if res["first_span"]:
                case["span"] = res["first_span"]
            case["_stock_codes"] = res["codes"]
            case["_stock_exit"] = res["exit"]
        cases.append(case)
        if (idx + 1) % 24 == 0:
            print(f"..{idx + 1}/{len(combos)}", file=sys.stderr)
    ok = sum(1 for c in cases if c["expect"] == "accept")
    print(f"probed {len(cases)} combos: accept={ok} reject={len(cases) - ok}", file=sys.stderr)
    if args.out:
        pathlib.Path(args.out).write_text(json.dumps(cases, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        print(f"wrote {args.out}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
