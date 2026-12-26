#!/usr/bin/env bash
# Regenerates expected accept/reject + rule inventory hashes from the V1 ANTLR
# recognizer (test-only build tag `oracle`). Output lives outside Git.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
OUT="${ORACLE_OUT:-$LOCALAPPDATA/Temp/opencode/grammar-oracle-out}"
mkdir -p "$OUT"

emit() {
  local id="$1" dir="$2"
  ORACLE_ROOT="$dir" ORACLE_OUT="$OUT/$id.jsonl" \
    go test -tags oracle "$ROOT/compiler/internal/parser/antlroracle" \
      -run TestEmitOracle -count=1 -v | tail -2
  echo "$id: $(wc -l < "$OUT/$id.jsonl") rows sha256=$(sha256sum "$OUT/$id.jsonl" | cut -d' ' -f1)"
}

emit stock.1140 'C:/Users/N0BODY/.vscode/extensions/craftlandstudio.ffugclanguage-1.12.0/library/release'
emit project.pvz 'C:/Users/N0BODY/Documents/Craftland Studio/Projects/PlantsVsZombiesFCC/Assets'
emit compiler-v2.authored "$ROOT/compiler-v2/parser/testdata/matrix"
