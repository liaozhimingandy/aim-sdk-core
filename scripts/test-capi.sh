#!/usr/bin/env bash
# Linux/macOS C ABI smoke test: build, compile C example, run Python.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${1:-$ROOT/build}"
cd "$ROOT"

./scripts/build-capi.sh "$OUT_DIR"

CC_BIN="${CC:-cc}"
case "$(uname -s)" in
  Darwin)
    "$CC_BIN" -O2 -I capi examples/capi/smoke.c \
      -L "$OUT_DIR" -laim_sdk -Wl,-rpath,"$OUT_DIR" -o "$OUT_DIR/aim_capi_smoke"
    ;;
  *)
    "$CC_BIN" -O2 -I capi examples/capi/smoke.c \
      -L "$OUT_DIR" -laim_sdk -Wl,-rpath,'$ORIGIN' -o "$OUT_DIR/aim_capi_smoke"
    ;;
esac

"$OUT_DIR/aim_capi_smoke"
case "$(uname -s)" in
  Darwin) LIB="$OUT_DIR/libaim_sdk.dylib" ;;
  *)      LIB="$OUT_DIR/libaim_sdk.so" ;;
esac
AIM_SDK_LIBRARY="$LIB" python3 bindings/python/test_smoke.py
