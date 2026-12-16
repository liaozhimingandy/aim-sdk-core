#!/usr/bin/env bash
# Build libaim_sdk.so for each Android ABI and place it where the Gradle
# externalNativeBuild (CMake) expects the imported Go shared library.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${1:-$ROOT/platforms/android/aim-sdk/src/main/jniLibs}"
SDK_ROOT="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/usr/local/lib/android/sdk}}"
NDK="${ANDROID_NDK_HOME:-$SDK_ROOT/ndk/27.0.12077973}"
TOOLCHAIN="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
API=24

if [[ ! -x "$TOOLCHAIN/aarch64-linux-android${API}-clang" ]]; then
  echo "Android NDK toolchain not found: $TOOLCHAIN" >&2
  exit 1
fi

cd "$ROOT"

build_abi() {
  local abi="$1" goarch="$2" goarm="$3" cc="$4"
  local out="$OUT_DIR/$abi"
  mkdir -p "$out" "$ROOT/build/android/$abi"

  echo "building $abi (GOARCH=$goarch${goarm:+ GOARM=$goarm})"
  CGO_ENABLED=1 GOOS=android GOARCH="$goarch" GOARM="$goarm" CC="$cc" \
    go build -tags aim_sdk -trimpath -ldflags="-s -w" -buildmode=c-shared \
    -o "$out/libaim_sdk.so" ./capi

  # Keep the generated header next to the ABI build output as documented in
  # platforms/android/aim-sdk/src/main/cpp/CMakeLists.txt.
  cp "$out/libaim_sdk.h" "$ROOT/build/android/$abi/aim_unified.h"
}

build_abi "arm64-v8a" "arm64" "" "$TOOLCHAIN/aarch64-linux-android${API}-clang"
build_abi "armeabi-v7a" "arm" "7" "$TOOLCHAIN/armv7a-linux-androideabi${API}-clang"
build_abi "x86_64" "amd64" "" "$TOOLCHAIN/x86_64-linux-android${API}-clang"

echo "built Android C ABI libraries under $OUT_DIR"
