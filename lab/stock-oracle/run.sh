#!/usr/bin/env bash
# G1 stock expected-matrix generator (Phase 8, GRAMMAR-first).
# Seeds: lab/stock-oracle/seeds.json (gen_seeds.py). Runs ONLY stock fccompile.exe
# on isolated fixture workspaces; never compiles a full project.
# Output: expected/matrix.jsonl + expected/pins.json + per-case
# expected/<case>/out artifacts (deterministic stable fields).
set -euo pipefail
export PYTHONIOENCODING=utf-8

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
# Stock discovery (Phase 8R Inc10): env override first, then the
# installed Studio release, then the VSCode ext library. The old
# hardcode pointed at ext 1.12.0, which no longer exists; both
# current candidates ship the same 1.14.1 binary (dac143c3...).
STOCK="${FC_1140_EXE:-}"
if [ -z "$STOCK" ]; then
  # .real.exe first: once our wrapper occupies the slot,
  # fccompile.exe is no longer stock; the .real backup
  # always carries the verified stock bytes.
  for cand in \
    "${LOCALAPPDATA:-}/Programs/Craftland Studio/resources/LocalData/Utilities/UGCLanguage/release/fccompile.real.exe" \
    "${LOCALAPPDATA:-}/Programs/Craftland Studio/resources/LocalData/Utilities/UGCLanguage/release/fccompile.exe" \
    "$HOME/.vscode/extensions/craftlandstudio.ffugclanguage-1.12.1/library/release/fccompile.exe"; do
    if [ -f "$cand" ]; then STOCK="$cand"; break; fi
  done
fi
if [ -z "$STOCK" ] || [ ! -f "$STOCK" ]; then
  echo "FATAL: stock fccompile.exe not found; set FC_1140_EXE" >&2
  exit 1
fi
TOOLCHAIN_DIR="$(dirname "$STOCK")"
EDITOR_PIN="${FC_EDITOR_ROOT:-${CRAFTLAND_PROJECTS_ROOT:?set CRAFTLAND_PROJECTS_ROOT}/PlantsVsZombiesFCC/Temp/UGCLanguage/editorGen}"
WORK="${TMPDIR:-/tmp}/phase8-stock-oracle"
OUT="$HERE/expected"
mkdir -p "$OUT" "$WORK"
rm -rf "$WORK/cases"
mkdir -p "$WORK/cases"

python "$HERE/gen_seeds.py" >/dev/null
python - "$TOOLCHAIN_DIR" "$EDITOR_PIN" "$OUT/pins.json" <<'PY'
import hashlib, json, pathlib, sys
tc, ed, out = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]), sys.argv[3]
def sha(p):
    h = hashlib.sha256()
    h.update(pathlib.Path(p).read_bytes())
    return h.hexdigest()
pins = {
    "stockExeSha256": sha(tc / "fccompile.exe"),
    "builtinSymbolSha256": sha(tc / "BuiltinSymbol.json"),
    "editorGenSymbolSha256": sha(ed / "EditorGenSymbol.json"),
    "editorGenLibSha256": sha(ed / "EditorGenLib.fcc"),
}
pathlib.Path(out).write_text(json.dumps(pins, indent=2) + "\n", encoding="utf-8", newline="\n")
print("pins:", pins["stockExeSha256"][:12])
PY
EXPECTED_STOCK_SHA="$(python -c "import json,sys;print(json.load(open(sys.argv[1]))['stockExeSha256'])" "$OUT/pins.json")"
CATALOG_SHA="$(python -c "import json,sys;print(json.load(open(sys.argv[1], encoding='utf-8'))['pins']['stockExeSha256'])" "$HERE/../oracle/catalog.json")"
if [ "$EXPECTED_STOCK_SHA" != "$CATALOG_SHA" ]; then
  echo "FATAL: stock sha mismatch catalog ($EXPECTED_STOCK_SHA != $CATALOG_SHA)" >&2
  exit 1
fi

python - "$HERE/seeds.json" "$WORK/seeds.tsv" <<'PY'
import json, sys
doc = json.load(open(sys.argv[1], encoding="utf-8"))
with open(sys.argv[2], "w", encoding="utf-8", newline="\n") as f:
    for s in doc["seeds"]:
        if not s.get("run", True):
            continue
        f.write("\t".join([s["case"], s["source"], s["grammarRef"], s["editorGenKind"],
                           s["assetsDir"], ",".join(s["files"]), s["fixtureSha256"]]) + "\n")
PY

: > "$OUT/matrix.jsonl"
while IFS=$'\t' read -r case source grammar editor_kind assets_dir files fixture_sha; do
  [ -n "$case" ] || continue
  case_work="$WORK/cases/$case"
  rm -rf "$case_work"
  mkdir -p "$case_work/Assets" "$case_work/EditorGen" "$case_work/out"
  # EditorGen pin: copy symbol to work root too (stock resolves -s relative to root).
  case "$editor_kind" in
    pvz-pin)
      cp "$EDITOR_PIN/EditorGenSymbol.json" "$EDITOR_PIN/EditorGenLib.fcc" "$case_work/EditorGen/"
      cp "$EDITOR_PIN/EditorGenSymbol.json" "$case_work/"
      ;;
    fixture:*)
      src="$REPO/${editor_kind#fixture:}"
      cp "$src"/* "$case_work/EditorGen/"
      cp "$case_work/EditorGen/EditorGenSymbol.json" "$case_work/"
      ;;
    *) echo "FATAL: unknown editorGenKind $editor_kind" >&2; exit 1 ;;
  esac
  IFS=',' read -ra file_list <<< "$files"
  for fn in "${file_list[@]}"; do
    cp "$REPO/$assets_dir/$fn" "$case_work/Assets/"
  done
  set +e
  timeout 60 "$STOCK" -i "$case_work/Assets" -o "$case_work/out" -e "$case_work/EditorGen" -s EditorGenSymbol.json -g \
    > "$case_work/stdout.log" 2> "$case_work/stderr.log"
  code=$?
  set -e
  # Materialize this case's stock output as a frozen artifact
  # (Phase 8R Inc10: the schema probe gate decodes these).
  # Blob file names encode the absolute work path and routinely
  # exceed Windows' 260-char path limit once committed under
  # expected/<case>/out/, so the frozen copies use short
  # surrogate names (g0, a0.fccb, ...) with manifest keys
  # remapped to match; file contents stay byte-identical.
  rm -rf "$OUT/$case/out"
  mkdir -p "$OUT/$case/out"
  python - "$case_work/out" "$OUT/$case/out" <<'PY'
import json, pathlib, shutil, sys
src, dst = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
dst.mkdir(parents=True, exist_ok=True)
names = sorted(p.name for p in src.iterdir() if p.is_file() and p.name != "ScriptManifest.json")
mapping = {}
gi = ai = 0
for n in names:
    if n.endswith(".fccb"):
        new = f"a{ai}.fccb"; ai += 1
    else:
        new = f"g{gi}"; gi += 1
    mapping[n] = new
    shutil.copy(src/n, dst/new)
mp = src / "ScriptManifest.json"
if mp.exists():
    doc = json.loads(mp.read_text(encoding="utf-8"))
    def remap(x):
        if isinstance(x, dict):
            return {mapping.get(k, k): remap(v) for k, v in x.items()}
        if isinstance(x, list):
            return [remap(v) for v in x]
        if isinstance(x, str):
            return mapping.get(x, x)
        return x
    doc = remap(doc)
    (dst / "ScriptManifest.json").write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
PY
  python - "$case" "$source" "$grammar" "$editor_kind" "$fixture_sha" "$code" \
    "$case_work/stderr.log" "$case_work/out" "$EXPECTED_STOCK_SHA" "$case_work" >> "$OUT/matrix.jsonl" <<'PY'
import hashlib, json, pathlib, re, sys
case, source, grammar, editor_kind, fixture_sha = sys.argv[1:6]
code = int(sys.argv[6])
stderr = pathlib.Path(sys.argv[7]).read_text(encoding="utf-8", errors="replace")
out_dir, stock_sha, work = pathlib.Path(sys.argv[8]), sys.argv[9], pathlib.Path(sys.argv[10])
codes = sorted(set(re.findall(r"Error_[A-Za-z0-9_]+", stderr)))
messages = [ln.strip() for ln in stderr.splitlines() if ln.startswith("[Error_")]
spans = sorted(set(re.sub(r"^.*/", "", m) for m in re.findall(r"[\w./\\-]+\.fc[gc]:\d+:\d+", stderr)))
setup_ok = code != 124 and "LoadSymbolFile failed" not in stderr and "file not found" not in stderr.lower()
files = sorted(p.name for p in out_dir.iterdir() if p.is_file())
# NOTE: stock output bytes are NOT run-to-run deterministic (GenCustomUID counter
# + Go map order, F-REA-007), so raw artifact hashes are deliberately NOT pinned
# in the matrix. Only stable fields (exit, codes, spans, fileCount, manifestPaths)
# are recorded; normSha256 covers exactly those.
def norm_path(p):
    p = str(p).replace("\\", "/")
    if "/Assets/" in p:
        return "./Assets/" + p.rsplit("/Assets/", 1)[1]
    return p.rsplit("/", 1)[-1]
def canon(obj):
    if isinstance(obj, dict):
        return {k: canon(obj[k]) for k in sorted(obj)}
    if isinstance(obj, list):
        items = [canon(x) for x in obj]
        if all(isinstance(x, str) for x in items):
            return sorted(items)
        return sorted(items, key=lambda x: json.dumps(x, sort_keys=True))
    if isinstance(obj, str) and "/Assets/" in obj:
        return norm_path(obj)
    return obj
manifest_paths = []
manifest_norm_sha = None
mp = out_dir / "ScriptManifest.json"
if mp.exists():
    try:
        mparsed = json.loads(mp.read_text(encoding="utf-8"))
        manifest_paths = sorted(norm_path(p) for p in mparsed.get("GraphID2Path", {}).values())
        manifest_norm_sha = hashlib.sha256(json.dumps(canon(mparsed), sort_keys=True, ensure_ascii=False).encode("utf-8")).hexdigest()
    except Exception:
        manifest_paths = []
        manifest_norm_sha = None
norm = {"exit": code, "codes": codes, "spans": spans, "files": len(files), "manifestPaths": manifest_paths, "messages": messages}
norm_sha = hashlib.sha256(json.dumps(norm, sort_keys=True).encode()).hexdigest()
row = {"case": case, "source": source, "grammarRef": grammar, "editorGenKind": editor_kind,
       "fixtureSha256": fixture_sha, "exit": code, "setupOk": setup_ok, "codes": codes,
       "spans": spans, "fileCount": len(files), "manifestPaths": manifest_paths,
       "messages": messages, "normSha256": norm_sha, "stockSha256": stock_sha}
sys.stdout.buffer.write((json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n").encode("utf-8"))
PY
  printf '%-28s exit=%d codes=%s\n' "$case" "$code" "$(head -c 120 "$case_work/stderr.log" | tr '\n\t' ' ')"
done < "$WORK/seeds.tsv"

echo "matrix written: $OUT/matrix.jsonl ($(wc -l < "$OUT/matrix.jsonl") rows)"
