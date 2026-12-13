# AIM Core SDK CI 实施说明

## 1. 目标与边界

本阶段为 `aim-core-sdk` 建立独立 GitHub Actions CI/CD。只增加 CI 配置、构建脚本和必要的 Dependabot，不修改 SDK 核心架构、消息协议、数据库和公开 API。

## 2. Workflow 清单

| 文件 | 触发 | 作用 |
|---|---|---|
| `.github/workflows/ci.yml` | `workflow_call`、PR→main、非 main 分支 push、手动、每周日 18:00 UTC | 核心检查；main 事件时调用完整构建 |
| `.github/workflows/main.yml` | push→main | 调用 `ci.yml`，保证主分支执行完整 CI |
| `.github/workflows/build.yml` | `workflow_call`、`workflow_dispatch` | 全平台构建与产物归档；输入 `build_mobile` |
| `.github/workflows/release.yml` | push tag `v*` | 标签校验、全量测试、全平台构建、Release Artifact 草稿 |
| `.github/workflows/security.yml` | PR→main、push main、每周一 03:17 UTC、手动 | Dependency Review、govulncheck、CodeQL |

`workflows-disabled/` 保留旧 OpenIM 工作流，不再触发；未删除。

## 3. 触发与并发

- PR 到 main：执行 `go-test`，覆盖 build、vet、test、coverage。
- 功能分支 push：执行基础 `go-test`。
- main push：`main.yml` 调用 `ci.yml`；`ci.yml` 的 `build` job 再调用 `build.yml`，`build_mobile=true`。
- Tag `v*`：Release 工作流，先校验 tag 格式与 tag commit，再全量测试和全平台构建。
- 手动：可单独运行 CI、Build、Security。
- 定时：CI 每周一次，Security 每周一次。
- 并发组按 workflow + ref 区分；PR 的旧运行可取消，正式 Release 设置 `cancel-in-progress: false`。

## 4. Runner 与 Go

| 项目 | 配置 |
|---|---|
| Linux | `ubuntu-latest` |
| Windows | `windows-latest`，仅 Windows DLL |
| macOS | `macos-latest`，仅 dylib、iOS XCFramework |
| Go | `actions/setup-go` 读取 `go-version-file: go.mod`，模块缓存开启 |
| 实际声明版本 | `go 1.27.0` |
| 本地验证版本 | `go1.27.5 windows/amd64` |

没有使用自托管 Runner，没有使用 Go 预发布版本。

## 5. 构建任务

| Job | Runner | 内容 |
|---|---|---|
| `go-test` | Ubuntu | `go build`、`go vet`、`go test`、覆盖率、coverage artifact |
| `linux-amd64/arm64` | Ubuntu | Go 包、C 动态库、元数据、SHA256、artifact |
| `windows-amd64` | Windows | DLL + 头文件、PE Machine 校验、元数据、SHA256 |
| `darwin-amd64/arm64` | macOS | dylib、`file`/`lipo` 架构校验、元数据 |
| `wasm` | Ubuntu | `aim.wasm`、`wasm_exec.js`、`go_js_wasm_exec`、非空校验 |
| `android` | Ubuntu | SDK/NDK/gomobile，AAR 三 ABI 校验 |
| `ios` | macOS | gomobile `AIMCore.xcframework`，校验 `ios-arm64`，写 `SIGNING_STATUS.txt` |
| `summary` | Ubuntu | 汇总成功/失败/跳过/取消、产物文件数；失败退出 1 |

## 6. 产物命名与保留

- `aim-core-sdk-<sha>-linux-amd64` / `linux-arm64`
- `aim-core-sdk-<sha>-windows-amd64`
- `aim-core-sdk-<sha>-darwin-amd64` / `darwin-arm64`
- `aim-core-sdk-<sha>-wasm`
- `aim-core-sdk-<sha>-android`
- `aim-core-sdk-<sha>-ios`
- 普通构建保留 14 天；Release 保留 90 天；覆盖率保留 7 天。

每个平台目录含 `build-info.json` 与 `SHA256SUMS`。

## 7. 安全与权限

- 全局 `permissions: contents: read`。
- CodeQL 单独授予 `security-events: write`、`actions: read`。
- 不使用 Secrets，不硬编码凭据。
- 所有 Action 固定 commit SHA。
- Dependabot 每周更新 `github-actions` 与 `gomod`，忽略 `golang.org/x/mobile`，避免 gomobile 自动升级破坏绑定。

## 8. 当前限制

- 仓库未配置 Git remote，上述 workflow 未在 GitHub 上真实运行。
- GitHub 表达式语义未由 actionlint 校验；只完成 PyYAML 语法校验。
- Release 不自动创建 GitHub Release、不推送镜像、不部署。
