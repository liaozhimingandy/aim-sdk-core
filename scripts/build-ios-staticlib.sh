#!/usr/bin/env bash
# 构建 iOS 可用的 Go Core 静态库（c-archive），输出 device 与 simulator 两套。
#
#   ./scripts/build-ios-staticlib.sh [输出目录]
#
# 产物：
#   <out>/ios-device/libaim_sdk.a        arm64 / platform=iOS / minos=$IOS_MIN
#   <out>/ios-sim/libaim_sdk.a           arm64 + x86_64 / platform=iOS-Simulator
#   <out>/headers/{libaim_sdk.h,aim_unified.h}
#
# 关键点（历史事故，勿改）：
#   * 必须显式传 `-target`。只给 `-isysroot`/`-arch` 时 clang 会按宿主 macOS 目标链接，
#     产出的是 "macOS 平台的 dylib"（LC_BUILD_VERSION.platform=1），iOS 根本链不上。
#   * 必须用 `-buildmode=c-archive`（静态库）。`c-shared` 产出 dylib，App 需要额外嵌入+签名，
#     App Store 也不接受裸 dylib。
#   * 每个切片单独构建，再用 lipo 合并模拟器的 arm64/x86_64，不要用 -arch 多次链接同一个 Go 包。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${1:-$ROOT/build/ios-static}"
IOS_MIN="${IOS_MIN:-16.0}"
GO_TAGS="${GO_TAGS:-aim_sdk}"
# 默认剥掉符号表与 DWARF（-s -w）：
#   * 静态库会随 App 一起分发，未剥离时模拟器 fat 切片约 101 MiB，
#     GitHub 单文件上限 100 MiB，产物无法提交进 App 仓库（也不再需要随包传调试符号）；
#   * Go 的 pclntab 仍保留，panic 栈照样能解析出函数名/行号；
#   * 需要带完整符号排查时：GO_LDFLAGS="" ./scripts/build-ios-staticlib.sh
GO_LDFLAGS="${GO_LDFLAGS--s -w}"

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "此脚本只能在 macOS 上运行（需要 Xcode SDK 与 cgo）。" >&2
  exit 1
fi
if ! command -v xcrun >/dev/null 2>&1; then
  echo "缺少 xcrun：请先安装 Xcode 命令行工具。" >&2
  exit 1
fi

DEVICE_SDK="$(xcrun --sdk iphoneos --show-sdk-path)"
SIM_SDK="$(xcrun --sdk iphonesimulator --show-sdk-path)"
CLANG_DEVICE="$(xcrun --sdk iphoneos -f clang)"
CLANG_SIM="$(xcrun --sdk iphonesimulator -f clang)"

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR/ios-device" "$OUT_DIR/ios-sim" "$OUT_DIR/headers"

build_slice() {
  local goarch="$1" sdk="$2" clang="$3" target="$4" arch="$5" outdir="$6"
  local log="${outdir}/go-build-${goarch}-$(echo "$target" | tr -c 'a-zA-Z0-9.-' '_').log"
  echo "==> GOOS=ios GOARCH=${goarch} target=${target} (日志: $log)"
  if ! (
    cd "$ROOT"
    CGO_ENABLED=1 GOOS=ios GOARCH="$goarch" CC="$clang" \
    CGO_CFLAGS="-target ${target} -arch ${arch} -isysroot ${sdk}" \
    CGO_LDFLAGS="-target ${target} -arch ${arch} -isysroot ${sdk}" \
    go build \
      -tags "$GO_TAGS" \
      -trimpath \
      -ldflags="$GO_LDFLAGS" \
      -buildmode=c-archive \
      -o "${outdir}/libaim_sdk_${goarch}.a" \
      ./capi
  ) >"$log" 2>&1; then
    # cgo 的报错可能上千行，全量进日志会被 CI 截断；这里只摘末尾，保证报错可见。
    echo "---- go build 失败（$target），日志末尾 ----" >&2
    tail -n 60 "$log" >&2
    echo "---- 完整日志: $log ----" >&2
    exit 1
  fi
}

build_slice arm64 "$DEVICE_SDK" "$CLANG_DEVICE" "arm64-apple-ios${IOS_MIN}" arm64 "$OUT_DIR/ios-device"
build_slice arm64 "$SIM_SDK" "$CLANG_SIM" "arm64-apple-ios${IOS_MIN}-simulator" arm64 "$OUT_DIR/ios-sim"
build_slice amd64 "$SIM_SDK" "$CLANG_SIM" "x86_64-apple-ios${IOS_MIN}-simulator" x86_64 "$OUT_DIR/ios-sim"

# c-archive 会顺带生成 libaim_sdk_<arch>.h，统一改成 libaim_sdk.h
DEVICE_H="$OUT_DIR/ios-device/libaim_sdk_arm64.h"
[[ -f "$DEVICE_H" ]] && cp "$DEVICE_H" "$OUT_DIR/headers/libaim_sdk.h"
cp "$ROOT/platforms/ios/Sources/CAIM/include/aim_unified.h" "$OUT_DIR/headers/aim_unified.h"

mv "$OUT_DIR/ios-device/libaim_sdk_arm64.a" "$OUT_DIR/ios-device/libaim_sdk.a"
lipo -create \
  "$OUT_DIR/ios-sim/libaim_sdk_arm64.a" \
  "$OUT_DIR/ios-sim/libaim_sdk_amd64.a" \
  -output "$OUT_DIR/ios-sim/libaim_sdk.a"
rm -f "$OUT_DIR"/ios-sim/libaim_sdk_*.a

echo "==> 校验切片"
lipo -info "$OUT_DIR/ios-device/libaim_sdk.a"
lipo -info "$OUT_DIR/ios-sim/libaim_sdk.a"
python3 "$ROOT/scripts/ci/verify-apple-staticlib.py" "$OUT_DIR/ios-device/libaim_sdk.a" --expect-platform ios
python3 "$ROOT/scripts/ci/verify-apple-staticlib.py" "$OUT_DIR/ios-sim/libaim_sdk.a" --expect-platform ios-simulator

echo "==> 产物体积"
ls -lh "$OUT_DIR/ios-device/libaim_sdk.a" "$OUT_DIR/ios-sim/libaim_sdk.a"
echo "    （GitHub 单文件上限 100 MiB；iOS SDK 发布包里两个切片都要单独入库，需各自远小于该值）"

echo "OK: $OUT_DIR"
