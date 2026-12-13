# AIM Core SDK CI 最终报告

- 日期：2026-12-13
- 最终状态：**AIM_GITHUB_ACTIONS_CI_BLOCKED**
- 原因：两个仓库均未配置 GitHub remote，未获得云端执行授权；不能假装已执行云端构建。

## 1. 已交付配置

| 文件 | 状态 |
|---|---|
| `.github/workflows/ci.yml` | 已创建 |
| `.github/workflows/main.yml` | 已创建，push main 调用 ci |
| `.github/workflows/build.yml` | 已创建 |
| `.github/workflows/release.yml` | 已创建 |
| `.github/workflows/security.yml` | 已创建 |
| `.github/dependabot.yml` | 已创建 |
| `.github/workflows-disabled/` | 旧工作流保留，不触发 |
| `scripts/ci/write-build-meta.sh` | 已创建 |
| `scripts/build-capi.ps1` | 已扩展 Windows 编译器候选 |

报告：
- `reports/ci/AIM_SDK_CI_IMPLEMENTATION.md`
- `reports/ci/AIM_SDK_CLOUD_BUILD_REPORT.md`
- `reports/ci/AIM_SDK_PLATFORM_BUILD_REPORT.md`
- `reports/ci/AIM_SDK_CI_FINAL_REPORT.md`

## 2. Workflow 与触发

| Workflow | 触发 |
|---|---|
| `ci.yml` | `workflow_call`、PR→main、非 main push、手动、每周日 18:00 UTC |
| `main.yml` | push→main，调用 `ci.yml` |
| `build.yml` | `workflow_call`、手动，输入 `build_mobile` |
| `release.yml` | push tag `v*`，先校验 tag 与 commit，再全量测试与全平台构建 |
| `security.yml` | PR→main、push main、每周一 03:17 UTC、手动 |

## 3. 实际版本与 Runner

| 项目 | 值 |
|---|---|
| go.mod | `go 1.27.0` |
| 本地 Go | `go1.27.5 windows/amd64` |
| CI Go 安装 | `actions/setup-go` 读取 `go-version-file`；实际版本待首次云端运行记录 |
| Linux/macOS 构建 | `ubuntu-latest` / `macos-latest` |
| Windows | `windows-latest` |
| 自托管 Runner | 未使用 |

## 4. 平台结果

| 平台 | 配置 | 本地真实结果 | 云端结果 |
|---|---|---|---|
| Linux amd64 | 是 | 未执行 | 无 |
| Linux arm64 | 是 | 未执行 | 无 |
| Windows amd64 | 是 | **成功**，DLL 21,194,752 字节，PE `0x8664` | 无 |
| macOS amd64/arm64 | 是 | 未执行 | 无 |
| Android 三 ABI | 是 | 未执行 | 无 |
| iOS arm64 | 是 | 未执行 | 无 |
| WASM | 是 | **编译成功**，37,353,619 字节 | 无 |

## 5. 实际可用产物

本地产物：
- `build/ci-windows-amd64/aim_sdk.dll`
- `build/ci-windows-amd64/aim_sdk.h`
- `build/ci-windows-amd64/build-info.json`
- `build/ci-windows-amd64/SHA256SUMS`
- `build/ci-wasm/aim.wasm`
- `build/ci-wasm/build-info.json`
- `build/ci-wasm/SHA256SUMS`

SHA256：
- DLL：`810cead3983b062139cacc85825fc29239e45a309ac54c9f1d1c870974ac4180`
- WASM：`0f9880bd1ac336b8d9d588a75b10879b63d554a982d7b13cf8dcbd08d915b6ff`

## 6. 未支持与未验证

未支持为正式目标：
- Windows arm64 SDK。
- Android/iOS 签名、真机运行。
- WASM 浏览器真实登录（缺少 IndexedDB/sql.js 宿主桥接）。

未验证：
- 云端所有平台。
- GitHub Actions Artifact 下载与 SHA256。
- actionlint 语义校验。
- iOS XCFramework 真实生成。
- Android AAR 真实生成。

## 7. 失败任务

无云端运行，因此没有云端失败任务记录。已知风险：
- Windows Runner 的 MSYS2/MinGW GCC 路径。
- Linux arm64 交叉编译工具链。
- Android NDK/gomobile 首次兼容。
- iOS 未签名构建。
- WASM 只能编译，不能运行。

## 8. 产物下载与手动触发

配置远程后：
- UI：Actions → `AIM SDK Build` → Run workflow。
- CLI：`gh workflow run build.yml --repo <owner>/aim-core-sdk -f build_mobile=true`。
- 下载：`gh run download <run-id> -n aim-core-sdk-<sha>-<platform>`。
- 校验：`sha256sum -c SHA256SUMS`。

## 9. 最终判定

SDK 本地代码、Windows DLL、WASM 编译、Workflow YAML 已具备；但云端零运行、零产物、零运行记录，故不能标记 `COMPLETE`。状态为 `AIM_GITHUB_ACTIONS_CI_BLOCKED`，等待远程仓库接入后重新执行。
