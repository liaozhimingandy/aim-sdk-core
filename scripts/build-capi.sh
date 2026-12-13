#!/usr/bin/env bash
# Build the AIM SDK C ABI shared library for the current OS/architecture.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${1:-$ROOT/build}"
mkdir -p "$OUT_DIR"

case "$(uname -s)" in
  Darwin) LIB_NAME="libaim_sdk.dylib" ;;
  Linux)  LIB_NAME="libaim_sdk.so" ;;
  MINGW*|MSYS*|CYGWIN*) LIB_NAME="aim_sdk.dll" ;;
  *) echo "unsupported OS: $(uname -s)" >&2; exit 1 ;;
esac

cd "$ROOT"
CGO_ENABLED=1 go build \
  -tags aim_sdk \
  -trimpath \
  -ldflags="-s -w" \
  -buildmode=c-shared \
  -o "$OUT_DIR/$LIB_NAME" ./capi
cp capi/aim_sdk.h "$OUT_DIR/aim_sdk.h"
echo "built $OUT_DIR/$LIB_NAME"
