#!/usr/bin/env bash
# Installs fccompile + fcwrap built from this checkout (POSIX).
# Default prefix ~/.local (binaries in $PREFIX/bin, fcwrap.json
# template beside them). Set PREFIX or pass --prefix DIR.
# --uninstall removes installed files.
set -euo pipefail

PREFIX="${PREFIX:-$HOME/.local}"
ACTION=install
for arg in "$@"; do
  case "$arg" in
    --uninstall) ACTION=uninstall ;;
    --prefix=*) PREFIX="${arg#--prefix=}" ;;
    *) echo "unknown arg: $arg" >&2; exit 2 ;;
  esac
done

BIN_DIR="$PREFIX/bin"
repo_root="$(cd "$(dirname "$0")/.." && pwd)"

if [ "$ACTION" = uninstall ]; then
  for f in fccompile fcwrap fcwrap.json; do
    rm -f "$BIN_DIR/$f" && echo "removed $BIN_DIR/$f"
  done
  exit 0
fi

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
for bin in fccompile fcwrap; do
  echo "building $bin ..."
  (cd "$repo_root" && CGO_ENABLED=0 go build -trimpath -o "$stage/$bin" "./compiler/cmd/$bin")
done

mkdir -p "$BIN_DIR"
for bin in fccompile fcwrap; do
  cp "$stage/$bin" "$BIN_DIR/$bin"
  chmod +x "$BIN_DIR/$bin"
  echo "installed $BIN_DIR/$bin"
done

if [ ! -f "$BIN_DIR/fcwrap.json" ]; then
  cp "$repo_root/scripts/fcwrap.example.json" "$BIN_DIR/fcwrap.json"
  echo "wrote config template $BIN_DIR/fcwrap.json (mode: shadow; set stockExe)"
fi

case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) echo "note: add $BIN_DIR to PATH if not already present" ;;
esac
echo "done. Quick check: fccompile cache stats"
