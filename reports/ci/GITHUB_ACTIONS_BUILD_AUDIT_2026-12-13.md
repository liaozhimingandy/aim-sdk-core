# AIM SDK / Server GitHub Actions 构建审计与本地产物验证

- 审计日期：2026-12-13
- SDK 仓库：`D:\temp\im\workspace\aim-core-sdk`
- SDK 基线：`151e018f5567bf582e7428f205fc8e192a8ccd3c`（`quality/code-audit`）
- Server 仓库：`D:\temp\im\workspace\aim-server`
- Server 基线：`f6241de5d07dd35d71cf4b88a4b5af781c2a86ea`（`quality/code-audit`）
- 两仓库均未配置 GitHub remote，Actions 尚未真实运行过。
- 本报告只覆盖构建、测试、产物与发布链路，不涉及 Rust 重构和业务协议变更。

## 1. 结论摘要

**结论：不能直接判定“远端流水线可用”。审计发现 3 个 P0 级构建/产物问题、5 个 P1 级可靠性/门禁问题；P0 与可静态修复的 P1 已在本地修复并做了可离线验证，但移动端真实编译、Docker 镜像和 GitHub runner 仍需远端首跑确认。**

严重问题按优先级：

| 级别 | 问题 | 影响 | 当前状态 |
|---|---|---|---|
| P0 | Android / iOS 构建缺少 `golang.org/x/mobile` 模块前置依赖 | `gomobile bind` 在生成任何 AAR/XCFramework 之前直接退出；两个移动端 job 必然失败 | 已修复，本地 `gomobile bind -n` 通过前置检查 |
| P0 | Release artifact 使用 `merge-multiple: true` | 所有平台目录被压平，同名 `build-info.json`、`SHA256SUMS` 互相覆盖，release notes 的平台目录为空 | 已修复为分目录下载 + 平台目录归一化 |
| P0 | Windows DLL 编译器发现逻辑会落到 32 位 GCC | 重现本机 `cc1.exe: sorry, unimplemented: 64-bit mode not compiled in`，Windows job 失败 | 已修复为校验 `-dumpmachine`，本地 DLL 重新构建成功 |
| P1 | `govulncheck` 通过管道写文件 | 无 `pipefail` 时漏洞结果被 `tee` 的 0 退出码掩盖，安全门禁形同虚设 | 已修复 |
| P1 | Docker smoke 只验证 API 端口和容器 health | 其他 RPC、Kafka 消费、MinIO、消息链路崩溃时仍可能被判“healthy” | 已修复：检查 API、WS、全部 RPC 端口并扫描 `panic:` |
| P1 | Kafka service health 使用容器内 9092，却对外宣告 `localhost:19094` | broker 元数据会把容器内 health 客户端指向未监听的 19094，health 可能永远不通过 | 已修复：拆分 `PLAINTEXT/EXTERNAL` listener，内部 9092、外部 19094 |
| P1 | PostgreSQL 集成测试只检查 TCP 端口 | 不能证明是 PostgreSQL 19，也不能证明 migration 测试真的执行 | 已改为 `Wait for PostgreSQL`；版本由 `server_version=19.x` 测试断言保证 |
| P1 | Release 验证阶段不启动 PostgreSQL/Redis/Kafka/MinIO | `release.yml` 的 “Full tests” 中集成测试会因环境变量缺失而 `t.Skip`，tag 发布门禁并不包含真实基础设施 | 已修复：Server release 调用 `ci.yml` 完整集成 job 后再构建 |
| P2 | Android / iOS / WASM 产物验证偏弱 | Android 原先只查 `.so`，iOS 只 `grep ios-arm64`，WASM 只查文件非空 | Android 已补 `classes.jar`/Manifest/zip 完整性；WASM 已补 Node 运行 smoke；iOS 仍只做静态检查 |
| P2 | 普通 artifact 只保留 14 天，release 90 天 | 用户隔一段时间从远端下载时可能已过期 | 未修复；需要长期留存应改为 GitHub Release 或外部存储 |
| P2 | 分支 push 不自动产出制品 | 非 `main` 分支只跑测试；要拿产物需手动 `workflow_dispatch` 或推 `main`/tag | 设计如此，但不利于“分支验收下载” |
| P2 | Server Docker amd64 不保存镜像 tar，arm64 只 build 不运行 | 下载到的 `docker` artifact 只有日志和 inspect，不是可运行镜像；arm64 未做启动 smoke | 已修复 amd64：smoke 通过后 `docker save | gzip`；arm64 仍未运行 |
| P2 | Server Docker 运行阶段复制完整 `/go/pkg/mod`，基础镜像仍是 `golang:1.27-alpine` | 镜像显著膨胀，远端构建、上传、下载、部署都会变慢 | 未修复 |

## 2. 工作流拓扑

两个仓库结构一致：

- `main.yml`：仅 `push` 到 `main`，调用 `ci.yml`。
- `ci.yml`：PR 到 `main`、非 `main` 分支 push、`workflow_dispatch`、每周定时；SDK 跑 `go-test`，Server 跑 `go-test`、`go-vet` 和 PostgreSQL/Redis/Kafka/MinIO 集成 job。
- `build.yml`：可复用 + 可手动触发；SDK 构建 Linux amd64/arm64、Windows amd64、macOS amd64/arm64、WASM、Android、iOS；Server 构建 Linux amd64/arm64、Docker amd64、Docker arm64。
- `release.yml`：`release: published` 触发，校验 tag 指向 `GITHUB_SHA`，跑测试，调用 `build.yml`，汇总 release artifact，并把资产上传到 GitHub Release。
- `security.yml`：依赖审查、`govulncheck`、CodeQL。

链路本身是合法的嵌套 reusable workflow，`actionlint` 对 SDK 5 个、Server 6 个 YAML 均返回 0。

## 3. P0：Android / iOS 缺少 `golang.org/x/mobile` 模块依赖

### 现象

SDK `build.yml` 的 Android/iOS job 只执行：

```bash
go install golang.org/x/mobile/cmd/gomobile@v0.0.0-20261210021432-8278c22f72ca
gomobile init
gomobile bind ... ./aim_sdk/ ./aim_sdk_callback/
```

但当前 `go.mod` 没有 `golang.org/x/mobile`。该版本的 `gomobile bind` 在 `runBind` 中先调用 `mobileModuleAvailable()`，要求当前 module 能加载 `golang.org/x/mobile/bind`，否则直接报错：

```text
gomobile bind requires golang.org/x/mobile in the current module, but it is not in the module dependency graph.

Add it with:

	go get -tool golang.org/x/mobile/cmd/gobind
```

本地已实际复现该错误，且 `go list golang.org/x/mobile/bind` 返回：

```text
no required module provides package golang.org/x/mobile/bind
```

这不是“Android SDK/NDK 没装好”的问题，而是构建脚本在进入 NDK 编译前就退出了。因此 Android 和 iOS 两个 job 在 GitHub 上也会同样失败。

### 已做的修复

在 SDK `go.mod` 增加与 workflow 完全一致的 tool 依赖：

```text
tool golang.org/x/mobile/cmd/gobind
require golang.org/x/mobile v0.0.0-20261210021432-8278c22f72ca // indirect
```

修复后本地执行：

```powershell
gomobile bind -n -target=android/arm64,android/arm,android/amd64 `
  -o artifacts/android-test.aar ./aim_sdk/ ./aim_sdk_callback/
```

返回 0，并输出三套 ABI 的 `libgojni.so`、`javac` 生成命令，说明包组合、target 列表和模块前置检查都已通过。

### 副作用与风险

`go get -tool` 触发 MVS 升级，实际把以下依赖抬到了新版本：

```text
golang.org/x/image  v0.26.0 -> v0.49.0
golang.org/x/mod    v0.17.0 -> v0.44.0
golang.org/x/net    v0.39.0 -> v0.65.0
golang.org/x/sync   v0.13.0 -> v0.25.0
golang.org/x/sys    v0.32.0 -> v0.51.0
golang.org/x/text   v0.24.0 -> v0.45.0
golang.org/x/tools  v0.21.1-... -> v0.54.0
```

这是为了满足 gomobile 2026-12 版本的模块要求，不是业务代码需要。升级后 SDK `go build ./...`、`go test -count=1 ./...`、`go vet ./...` 均通过，`go mod verify` 通过。提交前建议单独 review `go.mod/go.sum`，不要和 workflow 修复混在一个无法解释的提交里。

## 4. P0：Release artifact 结构被 `merge-multiple` 破坏

### 原问题

两个 `release.yml` 都使用：

```yaml
- uses: actions/download-artifact@...
  with:
    pattern: aim-core-sdk-${{ github.sha }}-*
    path: release
    merge-multiple: true
```

`merge-multiple: true` 会把每个 artifact 的内容直接铺到 `release/` 根目录，不保留 artifact 名目录。每个平台 artifact 根目录都各有：

- `build-info.json`
- `SHA256SUMS`

结果：

1. 后下载的 `build-info.json` 覆盖前一个，最终只剩一个平台的元数据。
2. 平台目录层级被压平，`find release -mindepth 1 -maxdepth 1 -type d` 找不到任何目录，release notes 的 “Artifacts” 列表为空。
3. 用户下载后看到的不是“每平台一个目录”，而是混在一起的文件，无法判断哪个 DLL/SO/AAR 属于哪个平台。

Server 的 `release.yml` 同样如此，且 Linux amd64、Linux arm64、Docker、Docker arm64 的元数据文件冲突更严重。

### 已做的修复

两仓库改为：

```yaml
merge-multiple: false
```

并增加 `Normalize release layout`：

```bash
for dir in release/aim-core-sdk-${GITHUB_SHA}-*; do
  [ -d "$dir" ] || continue
  platform="${dir#release/aim-core-sdk-${GITHUB_SHA}-}"
  mv "$dir" "release/$platform"
done
```

Server 将前缀换成 `aim-server-`。

修复后的 release 结构应为：

```text
aim-core-sdk-release-vX.Y.Z/
├── linux-amd64/
├── linux-arm64/
├── windows-amd64/
├── darwin-amd64/
├── darwin-arm64/
├── wasm/
├── android/
├── ios/
├── SHA256SUMS
└── RELEASE_NOTES_DRAFT.md
```

Server 为：

```text
aim-server-release-vX.Y.Z/
├── linux-amd64/
├── linux-arm64/
├── docker/
├── docker-arm64/
├── SHA256SUMS
└── RELEASE_NOTES_DRAFT.md
```

每个平台目录内仍有自己的 `build-info.json` 和 `SHA256SUMS`，根级 `SHA256SUMS` 覆盖全部文件。

该修复只改了发布汇总结构，不改变任何构建产物内容。

## 5. P0：Windows 64 位编译器发现逻辑脆弱

### 原问题

原 workflow：

```powershell
$cc = "C:\msys64\mingw64\bin\gcc.exe"
if (-not (Test-Path $cc)) { $cc = (Get-Command gcc.exe -ErrorAction Stop).Source }
./scripts/build-capi.ps1 -OutDir "artifacts/windows-amd64" -CC $cc
```

风险：

- GitHub `windows-latest` 是否预装 `C:\msys64\mingw64\bin\gcc.exe` 未验证。
- 如果该路径不存在，`Get-Command gcc.exe` 可能命中 32 位 GCC。
- 本机已经真实出现过这个失败：不显式设置 `CC` 时，`runtime/cgo` 报 `cc1.exe: sorry, unimplemented: 64-bit mode not compiled in`。
- 原 `build-capi.ps1` 只检查文件存在，不检查目标架构。

### 已做的修复

1. `build.yml` 不再手工选 `$cc`，直接调用脚本，让脚本统一选择。
2. `scripts/build-capi.ps1` 增加：

```powershell
$target = (& $CC -dumpmachine 2>$null)
if (-not $target -or $target -notmatch '^(x86_64|amd64)') {
    throw "Compiler '$CC' is not a 64-bit target ..."
}
```

3. 本地重新执行脚本，输出：

```text
using C compiler: C:\Tools\llvm-mingw-20261202-ucrt-x86_64\bin\clang.exe (x86_64-w64-windows-gnu)
built artifacts\windows-amd64-check\aim_sdk.dll
```

产物大小 `21,194,752` bytes，与修复前一致。

### 仍需注意

该修复只能保证“选到 32 位编译器时明确失败”，不能保证 GitHub runner 一定装有 64 位编译器。若首跑仍报“找不到”，需要在 workflow 增加显式安装步骤，例如 `msys2/setup-msys2` 安装 `mingw-w64-x86_64-gcc`，而不是依赖 runner 镜像。

## 6. P1：安全门禁 `govulncheck` 被管道吞掉退出码

原代码：

```bash
"$(go env GOPATH)/bin/govulncheck" ./... 2>&1 | tee govulncheck.txt
```

bash 默认没有 `pipefail`，整个管道退出码取 `tee` 的 0。即使 `govulncheck` 发现漏洞并返回非 0，step 仍会成功。

已修复两仓库：

```bash
set -o pipefail
```

这是安全门禁的实质性修复，不是格式调整。

## 7. Server 构建与 Docker 链路问题

### 7.1 `postgres:19.0` 可用性

镜像 tag 本身存在。公开镜像记录显示 `postgres:19.0` 于 2026-11-26 发布，PostgreSQL 19.0 于 2026-11-19 GA。CI 启动 service 时不会因 tag 不存在而失败。

但要注意 PostgreSQL 19 官方镜像的数据目录布局变化；当前 service 容器没有挂载旧数据卷，因此本流水线不受影响。若未来给 CI 加持久化 volume，需要按新布局调整。

### 7.2 PostgreSQL 集成测试

`ci.yml` 的 “Verify PostgreSQL 19” 只做 TCP 连接：

```python
socket.create_connection(("127.0.0.1", 5432), 20)
```

这不能证明服务端真的是 19.x。真正能证明版本的是测试代码中的：

```go
version, err := db.ServerVersion(ctx)
if len(version) < 3 || version[:3] != "19." { ... }
```

`AIM_PG_DSN` 也确实被 `openTestDB` 读取；如果环境变量存在但数据库不可用，测试会 `t.Fatalf`，不会跳过。因此“设置了环境变量但没连上”不会被假通过。问题在于 CI 的额外 Verify 步骤没有价值，建议改成 `psql -c 'SHOW server_version'` 或删除。

### 7.3 Redis / Kafka / MinIO 集成测试

三个测试都用 `requireEnv`：

```go
value := os.Getenv(key)
if value == "" { t.Skipf(...) }
```

CI 对应 job 都设置了环境变量，所以正常会执行。需要注意：

- `release.yml` 的 “Full tests” 没有设置这些变量，因此 release 门禁中这三个集成测试会静默 `SKIP`，不会真正验证。
- Kafka CI 设置 `KAFKA_AUTO_CREATE_TOPICS_ENABLE=false`，但测试自身调用 `admin.CreateTopic`，所以不依赖自动建 topic，这一点没问题。
- Kafka 测试使用 `sarama.V3_6_0_0` 连接 `apache/kafka:3.9.1`，协议版本兼容。

### 7.4 Kafka service health 的 listener 冲突（已修复）

原配置：

```yaml
KAFKA_LISTENERS: PLAINTEXT://:9092,CONTROLLER://:9093
KAFKA_ADVERTISED_LISTENERS: PLAINTEXT://localhost:19094
ports:
  - 19094:9092
```

health 命令在容器内连接 `localhost:9092`，但 broker 宣告的是 `localhost:19094`；容器内没有监听 19094，health 可能永远不通过。

已改为：

```yaml
KAFKA_LISTENERS: PLAINTEXT://:9092,CONTROLLER://:9093,EXTERNAL://:19094
KAFKA_ADVERTISED_LISTENERS: PLAINTEXT://localhost:9092,EXTERNAL://localhost:19094
KAFKA_INTER_BROKER_LISTENER_NAME: PLAINTEXT
ports:
  - 19094:19094
```

容器内 health 用 9092，宿主 `AIM_KAFKA_ADDR=127.0.0.1:19094` 用 EXTERNAL。`ci.yml` 与 `build.yml` 两处都已修改。

### 7.5 Docker smoke 覆盖不足（已增强）

原 smoke 只检查 API 端口和容器 health。现已增加：

- 等待 `10002` API、`10001` WebSocket、`10140` msggateway、`10170` push、`10200` auth、`10220` conversation、`10240` friend、`10260` group、`10280` msg、`10300` third、`10320` user 全部监听；
- health 轮询改为 `break` 后继续做端口断言，避免“healthy 就提前 `exit 0`”漏掉后续检查；
- 扫描容器日志中的 `panic:`，发现即失败。

仍未覆盖真实登录、发消息、Kafka 消费、MinIO 和 PostgreSQL 写入；这些需要端到端脚本，属于后续增强，不在本次静态修复范围。

### 7.6 Docker 镜像体积与可下载性（部分修复）

Dockerfile 运行阶段仍是 `golang:1.27-alpine`，并复制完整 `/go/pkg/mod`，镜像仍然偏大。

可下载性已修复 amd64：smoke 通过后执行

```bash
docker save aim-server:ci-<run_number> | gzip -1 > artifacts/docker/aim-server-docker-linux-amd64.tar.gz
```

`aim-server-...-docker` artifact 现在包含可 `docker load` 的镜像 tar.gz、容器日志、inspect、`build-info.json` 和 `SHA256SUMS`。arm64 仍只有 OCI tar，且未做启动 smoke。

注意：镜像本身很大，加 tar 后 artifact 可能达到数百 MB 到 GB 级，需确认仓库 artifact 配额和下载体验。

## 8. SDK 平台产物验证现状

### 8.1 Android

原验证只检查 AAR 内三个 ABI 的 `libgojni.so`。这不能证明 AAR 可被 Android 工程消费：`classes.jar` 缺失、Manifest 损坏、Java 包名错误都可能仍然通过。

已补：

```bash
unzip -tq artifacts/android/aim_sdk.aar
for entry in AndroidManifest.xml classes.jar; do
  grep -q " $entry" artifacts/android/aar-contents.txt || exit 1
done
```

仍未验证：

- `classes.jar` 内是否真的有 `AimCore`/回调类；
- Java 包名是否与文档一致；
- AAR 是否能被一个最小 Gradle 工程 `implementation(files("aim_sdk.aar"))` 编译；
- 真机/模拟器加载 `.so`。

本地没有 NDK 27，无法完成真实 AAR 编译；`gomobile bind -n` 只验证了命令生成，不验证 clang/NDK 真正编译。GitHub 首跑仍需重点观察。

### 8.2 iOS

当前只：

```bash
test -d AIMCore.xcframework
plutil -p .../Info.plist > xcframework-info.txt
grep -q "ios-arm64" xcframework-info.txt
```

明确声明不签名、不设备运行。风险：

- 没有验证 `ios-arm64_x86_64-simulator` 是否存在（取决于 `-target=ios` 的实际输出）；
- 没有验证 Swift/Objective-C 工程能否链接；
- 没有验证 Info.plist 的 `SupportedPlatform`、`LibraryPath` 等字段。

本地无 macOS/Xcode，未验证。

### 8.3 WASM

原验证只 `test -s aim.wasm`。已补 Node smoke：

```javascript
WebAssembly.instantiate(fs.readFileSync('./aim.wasm'), go.importObject)
...
const required = ['initSDK', 'login', 'sendMessage', 'getAllConversationList'];
```

本地用同一脚本执行成功：

```text
runtime env wasm js
WASM exports OK: initSDK, login, sendMessage, getAllConversationList
```

这至少能证明 WASM 不是“能编译但不能实例化/注册导出函数”。

仍未验证：

- 浏览器环境；
- `initSDK` 的真实初始化（需要 IndexedDB/OPFS、网络、SQLite wasm 支持）；
- Web 客户端与 WASM 的实际联调。

### 8.4 测试覆盖

- SDK `ci.yml` 的 `go-test` 只在 `ubuntu-latest` amd64 跑。
- SDK `build.yml` 的 Windows/macOS/Linux arm64 只编译，不跑测试。
- Server `ci.yml` 的单测只在 ubuntu amd64 跑；Linux arm64 只编译。

本机已在 Windows amd64 跑通 SDK 全量测试，说明 Windows 单测并非不可行；建议至少给 Windows job 加 `go test ./...`，macOS 同理。

## 9. 本地构建与测试结果

### 9.1 SDK

环境：

```text
Go: go1.27.5 windows/amd64
C 编译器: C:\Tools\llvm-mingw-20261202-ucrt-x86_64\bin\clang.exe
GOMODCACHE: D:\temp\im\gomodcache-clean
GOPROXY: https://goproxy.cn,direct
```

结果：

| 检查 | 命令 | 结果 |
|---|---|---|
| 全量编译 | `go build -tags aim_sdk ./...` | 0 |
| 全量测试 | `go test -tags aim_sdk -count=1 ./...` | 0 |
| 静态检查 | `go vet -tags aim_sdk ./...` | 0 |
| 模块校验 | `go mod verify` | `all modules verified` |
| Windows DLL | `scripts/build-capi.ps1` | 0，`21,194,752` bytes（优化前） |
| Windows DLL（裁剪 gRPC） | `scripts/build-capi.ps1` | 0，`18,819,072` bytes |
| DLL 架构 | PE machine | `0x8664`（AMD64） |
| DLL SHA256（优化前） | `Get-FileHash` | `FB6F22A50A43DA04E4F1CCCA54DC420E6F264B0AE33FBFE468ED72579D20ACB6` |
| DLL 动态加载 | P/Invoke `aim_sdk_version` | 返回 `v0.1.0` |
| WASM 编译（优化前） | `GOOS=js GOARCH=wasm go build` | 0，`37,353,619` bytes |
| WASM 编译（裁剪 gRPC） | `go build -tags aim_sdk ...` | 0，`32,762,379` bytes |
| WASM 运行 | Node 22 + `wasm_exec.js` | 导出函数齐全 |
| gomobile 前置 | `gomobile bind -n -tags aim_sdk` 三 ABI | 0（仅 dry-run，构建命令已带 `-tags aim_sdk`） |

### 9.2 Server

环境同上，`CGO_ENABLED=0`。

结果：

| 检查 | 命令 | 结果 |
|---|---|---|
| 模块下载 | `go mod download` | 0 |
| 全量测试 | `go test -count=1 ./...` | 0 |
| 静态检查 | `go vet ./...` | 0 |
| Linux amd64 二进制 | 13 个 `cmd` 入口 | 13/13 成功，总计 `865,957,920` bytes |
| Windows amd64 二进制 | 13 个 `cmd` 入口 | 13/13 成功，总计 `886,860,800` bytes |
| Windows 可执行性 | `aim-api.exe -h` | 正常输出 Usage / flags |
| `aim-api` SHA256 | 本地 Linux 产物 | `1D0BD3264D081277210E7D2C35194D0E1E7548A63075B723EBA9317DE5006E73` |

Server 全量测试中：

- `pkg/localcache` 约 77 秒；
- `test/e2e`、`test/integration` 在未设置基础设施环境变量时通过或跳过；
- 本机没有 PostgreSQL/Redis/Kafka/MinIO 原生服务，未执行真实集成链路。

### 9.3 工作流静态校验

- 10 个 YAML 全部可被 PyYAML 解析。
- `actionlint v1.7.12` 对 SDK 和 Server 均返回 0。
- 已通过 GitHub API 校验主要 action pin：
  - `actions/checkout v7.0.1` -> `3d3c42e...`
  - `actions/setup-go v7.1.0` -> `d8cbb804...`
  - `actions/upload-artifact v7.0.2` -> `cf430e03...`
  - `actions/download-artifact v8.0.2` -> `9000827...`
  - `github/codeql-action v4.39.6` -> `8195958...`
  - Docker / setup-java / setup-android / dependency-review 的 pin 也与 tag 对应。

## 10. 本次实际修改

### SDK

```text
.github/workflows/build.yml       Windows 编译器选择、WASM smoke、Android AAR 校验
.github/workflows/release.yml     merge-multiple 修复 + 平台目录归一化
.github/workflows/security.yml    govulncheck pipefail
scripts/build-capi.ps1            64 位编译器目标校验
go.mod / go.sum                   golang.org/x/mobile tool 依赖及 MVS 升级
```

### Server

```text
.github/workflows/build.yml       Kafka listener 拆分、Docker smoke 端口断言、amd64 镜像 tar
.github/workflows/ci.yml          Kafka listener 拆分、PostgreSQL 等待步骤改名
.github/workflows/release.yml     调用 ci.yml 集成 job、merge-multiple 修复 + 平台目录归一化、GitHub Release 资产
.github/workflows/publish-image.yml 动态判断凭据，构建并推送 Docker Hub / 阿里云多架构镜像
.github/workflows/security.yml    govulncheck pipefail
Dockerfile                         运行镜像改为 Alpine + 编译产物 + 预编译 mage，移除 Go 工具链和模块缓存
.dockerignore                      排除 docs/reports/test，缩小构建上下文
```

未修改 Server 业务代码、未修改 `v0.1.0` tag、未推送远程、未删除 Go SDK 历史代码。

## 11. 远端首跑建议顺序

1. 先手动触发 SDK `AIM SDK Build`，只勾选 `build_mobile=false`，验证 Linux/Windows/macOS/WASM 四个 job。
2. 再触发 `build_mobile=true`，重点看 Android 的 `gomobile bind` 是否真的能找到 NDK 27，iOS 是否生成 `ios-arm64`。
3. 手动触发 Server `AIM Server Build`，先 `build_docker=false`，验证 13 个 Linux 二进制的双架构构建。
4. 再开 `build_docker=true`，重点看 Kafka service health 是否卡住、`mage start` 是否在 120 秒 health start-period 内起来。
5. 最后用测试 tag（不要移动 `v0.1.0`）在 GitHub 创建 Release，下载 `aim-core-sdk-release-*` 和 `aim-server-release-*`，确认目录结构是每平台一个目录、`SHA256SUMS` 可校验；GitHub Release 页面应同时出现每平台 zip 资产。
6. 下载后本地执行：
   ```bash
   sha256sum -c SHA256SUMS
   ```
   以及 SDK Windows DLL 的 `aim_sdk_version` 加载测试。

## 12. 未解决问题与限制

- GitHub Actions 从未真实运行，所有“已修复”只到本地静态/离线验证，不等于远端通过。
- Android 真实 AAR、iOS XCFramework 未在本机生成；无 NDK 27 / Xcode。
- Docker 镜像未在本机构建或启动；Docker Desktop/WSL 引擎不可用。
- `postgres:19.0`、`apache/kafka:3.9.1`、MinIO 镜像的实际拉取与 service health 未在本机验证。
- `release.yml` 的平台目录归一化逻辑只做了静态审查，未用真实 artifact 跑过。
- `go.mod` 的 tool 依赖引入了一次 MVS 升级，需要单独确认是否接受。
- 普通 artifact 14 天、release 90 天的保留期没有改动；长期下载仍需 Release 或外部存储。
- 两个仓库仍无 remote，无法给出真实 Actions run 链接或远端 artifact 链接。

## 13. 建议的下一步

优先级从高到低：

1. 用 `build_mobile=false` 先跑通 SDK 非移动端；再单独跑 Android/iOS。
2. 给 Android 增加一个最小 Gradle 消费工程，验证 AAR 可编译；给 iOS 增加一个最小 Swift 链接工程。
3. ~~修 Kafka listener/health 配置~~（已完成，需远端 Kafka service 首跑确认）。
4. ~~修 Docker smoke~~（已增加全部服务端口断言和 `panic:` 扫描）；真实登录+发消息链路仍建议后续补。
5. ~~把 PostgreSQL/Redis/Kafka/MinIO 集成测试纳入 release 门禁~~（Server release 已调用 `ci.yml`）。
6. 评估精简 Docker 运行阶段，去掉完整 `/go/pkg/mod`，或改为预编译 + 纯运行时镜像。
7. ~~评估把 release artifact 改为 GitHub Release~~（已完成，见第 14 节）。

## 14. 对齐 OpenIM 的发布方式

参考 OpenIM SDK 的 `sdk-releaser.yml` 和 Server 的 `release.yml`，两个 AIM 仓库已做以下调整：

- 触发方式从 `push: tags: v*` 改为 `release: types: [published]`，与 OpenIM 的发布事件驱动一致。
- `validate` 显式 checkout `github.event.release.tag_name`，避免手动/默认分支导致构建 commit 与 tag 不一致。
- `release-artifact` job 增加 `permissions: contents: write`。
- 仍保留 Actions artifact，同时把每个平台目录打成 zip，生成 `SHA256SUMS`，用 `softprops/action-gh-release@v2.2.1` 上传到 GitHub Release。
- 资产命名遵循 `aim-core-sdk-<tag>-<platform>.zip`、`aim-server-<tag>-<platform>.zip`；Server 的 docker 目录也会进入 `docker.zip`。
- 未增加 Docker registry 推送，因为当前没有 registry 凭据，且原约束不允许擅自扩大发布面。

### 14.1 新增镜像构建推送工作流

Server 新增 `.github/workflows/publish-image.yml`，并在 `release.yml` 中通过 `publish-image` job 调用。行为如下：

- 支持 `linux/amd64 + linux/arm64` 多架构构建。
- 动态读取凭据，有则推送：
  - Docker Hub：`DOCKERHUB_USERNAME`、`DOCKERHUB_TOKEN`，镜像名为 `<username>/aim-server`。
  - 阿里云：`ALIYUN_REGISTRY`（默认 `registry.cn-hangzhou.aliyuncs.com`）、`ALIYUN_NAMESPACE`（默认 `aim`）、`ALIYUN_USERNAME`、`ALIYUN_PASSWORD`。
- 任一 registry 有完整凭据就推送对应镜像；两个都有就一次构建、同时推两边。
- 两个 registry 都没有凭据时不失败，改为构建 OCI 多架构 tar 并上传 `aim-server-image-oci-<tag>` Actions artifact。
- tag 规则：`<release-tag>`、`sha-<12位commit>`，非预发布版本额外推 `latest`。
- 只在 `release: published` 或手动 `workflow_dispatch` 时运行，不随普通 push 构建镜像。

凭据在 Server 仓库 `Settings -> Secrets and variables -> Actions` 配置；缺少某一组时只跳过该 registry，不会让 workflow 失败。若后续要推 GHCR，可再增加 `packages: write` 和 `GITHUB_TOKEN` 登录，当前按用户要求只覆盖 Docker Hub 与阿里云。

### 14.2 镜像瘦身与构建提速

原 Dockerfile 的运行阶段直接使用 `golang:1.27-alpine`，并复制完整 `/go/pkg/mod` 和 magefile/third_party。本机模块缓存实测 `1,258.8 MB`，这些内容全部进入镜像，是镜像膨胀的主要来源。

已改为：

- 构建阶段固定 `--platform=$BUILDPLATFORM`，Go 在原生 amd64 runner 上交叉编译 `linux/amd64`、`linux/arm64`，不再用 QEMU 模拟编译。
- 在构建阶段执行 `mage -compile`，把 magefile 和 mageutil 编译成目标平台的静态 `aim-mage` 启动器；运行阶段不再需要 Go 工具链、`/go/pkg/mod`、`magefile.go`、`go.mod` 或 `third_party`。
- 运行阶段改为 `alpine:3.21`，只复制 `_output`、`config`、`start-config.yml`，并从构建阶段复制 `/etc/ssl`，避免在 arm64 运行层执行 `apk`。
- 健康检查从 `curl` 改为 BusyBox 自带 `wget`，入口仍是 `sh -c "aim-mage start && exec tail -f /dev/null"`，不新增运行时包。
- 已从 Server `build.yml` 和 `publish-image.yml` 移除 `docker/setup-qemu-action`。

本地实测：

- `mage -compile` Windows 版本 `7,587,328` bytes，`-l` 可列出 `build/check/start/stop` 四个 target。
- Linux amd64 `aim-mage` `4,944,032` bytes，ELF `machine=62`。
- Linux arm64 `aim-mage` `4,653,216` bytes，ELF `machine=183`（AArch64）。
- Linux amd64 13 个 cmd 二进制合计 `825.8 MB`；这部分仍是镜像主体，已使用 `-s -w` 构建，无法继续简单压缩。
- 预计新镜像未压缩体积约 `840 MB`；默认剔除 `aim-cmdutils` 后约 `795 MB`，相比复制 `/go/pkg/mod` 的旧镜像仍减少约 `1.25 GB`。

另将 `docker save` 改为 `gzip -9`，Release 资产 zip 改为 `zip -9 -qr`，在不改变格式的前提下尽量缩小下载包。由于本机 Docker 引擎不可用，尚未实际 `docker build` 测量最终镜像层大小。

进一步默认剔除 `aim-cmdutils`：该二进制 `44.88 MB`，是 seq/消息修复运维 CLI，不在 `start-config.yml` 服务列表内。Dockerfile 增加 `INCLUDE_CMDUTILS=false` 构建参数，默认不放入运行镜像；需要容器内保留运维命令时用 `--build-arg INCLUDE_CMDUTILS=true`。预计镜像再降到约 `795 MB` 未压缩。

按 `aim-rpc-third` 样本做 zlib-9 压缩测试，`74.66 MB -> 21.27 MB`，压缩率约 `0.285`；据此估算新镜像 registry 压缩层约 `230-250 MB`，实际以 Docker layer 压缩为准。

### 14.3 SDK 体积审计与裁剪

SDK 各平台产物不是同一套文件，不能用一个大小概括：

| 平台/产物 | 本机实测 | 状态 |
|---|---|---|
| Windows amd64 `aim_sdk.dll` | `21,194,752` bytes / `20.21 MiB` | 已构建 |
| Windows amd64 `aim_sdk.dll`（裁剪 gRPC） | `18,819,072` bytes / `17.95 MiB` | 已构建 |
| WASM `aim.wasm` | `37,353,619` bytes / `35.62 MiB` | 已构建 |
| WASM `aim.wasm`（裁剪 gRPC） | `32,762,379` bytes / `31.24 MiB` | 已构建 |
| Linux amd64 `libaim_sdk.so` | 未实测 | 本机无 Linux C 工具链 |
| macOS `libaim_sdk.dylib` | 未实测 | 本机无 macOS/Xcode |
| Android `aim_sdk.aar` | 未实测 | 本机无 NDK；AAR 内含 3 个 ABI 的 `libgojni.so` |
| iOS `AIMCore.xcframework` | 未实测 | 本机无 macOS/Xcode |

已落地的裁剪：

- 在 SDK 自己的 `third_party/aim-protocol` 副本中，给全部 12 个 `*_grpc.pb.go` 增加 `//go:build !aim_sdk`。SDK 只走 HTTP/WebSocket，不调用任何 gRPC Client；服务端协议和 Server 代码不受影响。
- `build-capi.ps1` / `build-capi.sh`、WASM、Android、iOS 构建统一增加 `-tags aim_sdk`，从而不把 `google.golang.org/grpc` 链进客户端产物。
- 保留 `-trimpath`、`-ldflags "-s -w"`；测试额外验证 `-buildid=`、`-extldflags "-Wl,--gc-sections"` 在当前 Windows DLL 上没有进一步收益。
- 裁剪后 Windows DLL 减少 `2,375,680` bytes（约 `11.2%`）；WASM 减少 `4,591,240` bytes（约 `12.3%`）。`go build -tags aim_sdk ./...`、`go vet -tags aim_sdk ./...`、`go test -tags aim_sdk -count=1 ./...` 和 `gomobile bind -n -tags aim_sdk` 均返回 0。

后续仍有空间但未实施：

- Android AAR 默认打 `arm64-v8a`、`armeabi-v7a`、`x86_64` 三套 `.so`。正式发布可只保留 `arm64-v8a`，或拆成 `arm64` 精简包和 `universal` 开发包，AAR 体积可接近减半。
- iOS 可把 device `ios/arm64` 与 simulator 分开打包，避免 XCFramework 同时携带两套静态库。
- WASM 还可用 `wasm-opt -Oz` 做二次压缩，但本机无 binaryen，且需验证 Go 1.27 WASM 特性兼容性；未写入 CI。
- `google.golang.org/grpc` 仍留在 `go.mod` 供非 SDK 构建使用，二进制已不再链接；是否从 SDK 模块依赖中移除需单独评估协议副本的复用方式。
- 不建议对 DLL 使用 UPX：会引入运行时解压、杀软误报和 c-shared 导出表风险，收益不足以抵消兼容性成本。



静态校验：两仓库 `actionlint` 均返回 0，更新后的 YAML 均可被 PyYAML 解析。由于仓库仍无 remote，`release: published` 事件尚未真实触发过。

## 15. 状态

```text
CI_AUDIT_LOCAL_FIXED_OPENIM_RELEASE_ALIGNED_IMAGE_PUBLISH_AND_SLIMMING_SDK_SIZE_OPTIMIZED_READY_REMOTE_RUN_PENDING
```

已修复 P0/P1 中的 Android 模块依赖、Release 目录结构、Windows 32 位编译器、`govulncheck` 管道、Kafka listener、Docker smoke 端口断言、Server release 集成门禁和 amd64 Docker 镜像 tar，并把发布方式对齐到 OpenIM 的 GitHub Release 资产模式；同时新增 Server 多架构镜像发布工作流，并把运行镜像从“Go 工具链 + 完整模块缓存”改为“Alpine + 编译产物 + 预编译 mage 启动器”。Android/iOS/Docker 真实构建、registry push 与 GitHub Actions 首跑仍未完成，因此不能标记为完全通过。
