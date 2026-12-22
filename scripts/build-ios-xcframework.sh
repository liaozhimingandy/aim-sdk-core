#!/usr/bin/env bash
# 产出可直接被 iOS App 使用的 SDK 发布包：AIMCore.xcframework + SwiftPM 包 + 校验信息。
#
#   ./scripts/build-ios-xcframework.sh [版本号]
#
# 输出：
#   dist/aim-sdk-ios-<version>/                可直接 .package(path:) 引用 / 拷进工程
#   dist/aim-sdk-ios-<version>.zip             可直接作为二进制分发包（SwiftPM url + checksum）
#   build/AIMCore.xcframework                  单独取用
#
# 设计原则：
#   * App 侧只链接预编译产物，绝不重新编译 Go Core（因此产物必须按 iOS 目标编译，不能是宿主 macOS 库）。
#   * 每个产物都带 build-info.json + SHA256SUMS，App 侧可用 checksum 固定依赖。
#   * 构建完立即校验切片平台/架构/最低版本，校验不过直接失败，不产出"看起来能用"的包。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-}"
IOS_MIN="${IOS_MIN:-16.0}"

if [[ -z "$VERSION" ]]; then
  if [[ "${GITHUB_REF_TYPE:-}" == "tag" ]]; then
    VERSION="${GITHUB_REF_NAME#v}"
  else
    VERSION="sha-$(git -C "$ROOT" rev-parse --short=6 HEAD)"
  fi
fi

STATIC_DIR="$ROOT/build/ios-static"
XCFRAMEWORK="$ROOT/build/AIMCore.xcframework"
DIST_ROOT="$ROOT/dist"
DIST_DIR="$DIST_ROOT/aim-sdk-ios-${VERSION}"
ZIP_PATH="$DIST_ROOT/aim-sdk-ios-${VERSION}.zip"

echo "==> 1/6 编译 iOS 静态库（device + simulator）"
IOS_MIN="$IOS_MIN" bash "$ROOT/scripts/build-ios-staticlib.sh" "$STATIC_DIR"

echo "==> 2/6 生成 XCFramework"
rm -rf "$XCFRAMEWORK"
mkdir -p "$ROOT/build"
xcodebuild -create-xcframework \
  -library "$STATIC_DIR/ios-device/libaim_sdk.a" -headers "$STATIC_DIR/headers" \
  -library "$STATIC_DIR/ios-sim/libaim_sdk.a" -headers "$STATIC_DIR/headers" \
  -output "$XCFRAMEWORK"

echo "==> 3/6 校验 XCFramework"
python3 "$ROOT/scripts/ci/verify-apple-staticlib.py" "$XCFRAMEWORK" --min-ios "$IOS_MIN"
VERIFY_OUT="$(python3 "$ROOT/scripts/ci/verify-apple-staticlib.py" "$XCFRAMEWORK" --json)"
echo "$VERIFY_OUT" > "$ROOT/build/xcframework-verify.json"

echo "==> 4/6 组装发布包 $DIST_DIR"
rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"
cp -R "$XCFRAMEWORK" "$DIST_DIR/AIMCore.xcframework"
mkdir -p "$DIST_DIR/Sources"
cp -R "$ROOT/platforms/ios/Sources/CAIM" "$DIST_DIR/Sources/CAIM"
# 发布包里由 binaryTarget（AIMCore）负责链接，module.modulemap 里的 `link "aim_sdk"`
# 会额外要求 -laim_sdk 搜索路径，去掉以免出现 "library not found for -laim_sdk"。
python3 - "$DIST_DIR/Sources/CAIM/module.modulemap" <<'PY'
import re, sys
path = sys.argv[1]
text = open(path, encoding="utf-8").read()
text = re.sub(r'^\s*link\s+"[^"]*"\s*$\n?', '', text, flags=re.MULTILINE)
open(path, "w", encoding="utf-8").write(text)
print(text.strip())
PY
mkdir -p "$DIST_DIR/Sources/AIMSDK"
cp "$ROOT"/platforms/ios/Sources/AIMSDK/*.swift "$DIST_DIR/Sources/AIMSDK/"
cp "$ROOT/platforms/ios/Distribution/Package.swift" "$DIST_DIR/Package.swift"
cp "$ROOT/scripts/ci/verify-apple-staticlib.py" "$DIST_DIR/verify-artifact.py"

GIT_COMMIT="$(git -C "$ROOT" rev-parse HEAD)"
GIT_COMMIT_SHORT="$(git -C "$ROOT" rev-parse --short=6 HEAD)"
sed -e "s|@@VERSION@@|${VERSION}|g" \
    -e "s|@@COMMIT@@|${GIT_COMMIT}|g" \
    -e "s|@@COMMIT_SHORT@@|${GIT_COMMIT_SHORT}|g" \
    -e "s|@@IOS_MIN@@|${IOS_MIN}|g" \
    "$ROOT/platforms/ios/Distribution/README.md" > "$DIST_DIR/README.md"

echo "==> 5/6 写入构建元信息与校验和"
GO_VERSION="$(go version 2>/dev/null | awk '{print $3}')"
BRANCH_NAME="${GITHUB_REF_NAME:-$(git -C "$ROOT" rev-parse --abbrev-ref HEAD)}"
python3 - "$DIST_DIR/build-info.json" "$VERSION" "$IOS_MIN" "$GIT_COMMIT" "$GIT_COMMIT_SHORT" "$GO_VERSION" "$BRANCH_NAME" "${GITHUB_RUN_ID:-local}" <<'PY'
import json, sys, datetime
(path, version, ios_min, commit, commit_short, go_version, branch, run_id) = sys.argv[1:9]
info = {
    "project": "aim-core-sdk",
    "version": version,
    "artifact": "AIMCore.xcframework (static library, go -buildmode=c-archive)",
    "platform": "ios",
    "minos": ios_min,
    "slices": ["ios-arm64", "ios-arm64_x86_64-simulator"],
    "integration": "SwiftPM binaryTarget / vendored XCFramework",
    "git_commit": commit,
    "git_commit_short": commit_short,
    "branch": branch,
    "go_version": go_version,
    "build_time": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "workflow_run_id": run_id,
}
with open(path, "w", encoding="utf-8") as handle:
    json.dump(info, handle, ensure_ascii=False, indent=2)
    handle.write("\n")
print(json.dumps(info, ensure_ascii=False, indent=2))
PY
# 校验和覆盖包内所有文件（不含 SHA256SUMS 自身）
( cd "$DIST_DIR" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 shasum -a 256 > SHA256SUMS )

echo "==> 6/6 打包 zip"
rm -f "$ZIP_PATH"
( cd "$DIST_ROOT" && zip -qry "$(basename "$ZIP_PATH")" "aim-sdk-ios-${VERSION}" )
ZIP_SHA="$(shasum -a 256 "$ZIP_PATH" | awk '{print $1}')"
echo "$ZIP_SHA  $(basename "$ZIP_PATH")" > "$ZIP_PATH.sha256"

echo "==> 打包结果体积"
ls -lh "$ZIP_PATH" "$DIST_DIR/AIMCore.xcframework"/*/libaim_sdk.a

cat <<EOF

iOS SDK 产物已生成
  目录      : $DIST_DIR
  压缩包    : $ZIP_PATH
  zip sha256: $ZIP_SHA

用法（SwiftPM）：
  A. 本地/内置引用（把整个目录拷进 App 仓库，例如 sdk/aim-sdk-ios）：
       .package(path: "sdk/aim-sdk-ios")
  B. 远程二进制引用：另建一个"壳包"仓库，其 Package.swift 里写
       .binaryTarget(name: "AIMCore", url: "<zip 直链>", checksum: "$ZIP_SHA")
     详见 docs/platform/AIM_IOS_SDK.md。
EOF
