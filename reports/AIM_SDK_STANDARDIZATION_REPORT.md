# AIM SDK 工程规范化与品牌清理报告

- 仓库：`D:\temp\im\workspace\aim-core-sdk`
- 分支：`quality/code-audit`，治理前 HEAD：`a8473ce2`
- 工具链：Go 1.27.5（`D:\temp\im\tools\go`），`CGO_ENABLED=0`
- 结论：`AIM_SDK_STANDARDIZATION_PARTIAL_WAITING_FOR_ACCEPTANCE`
  （唯一未闭环项为需要 CGO 的 sqlite 用例与需要真机/浏览器的 E2E，属环境限制，非代码缺陷）

## 1. 模块路径治理

| 项 | 内容 |
|----|------|
| 修改前 | `github.com/aim-im/aim-core-sdk/v3` |
| 修改后 | `aim/aim-sdk-core`（无版本后缀，AIM 内部模块路径） |
| 替换规模 | 243 个源文件、656 处 import 字符串；另有 Makefile、`.golangci.yml`、docs、CI 同步更新 |
| 提交范围 | 259 个受控文件变更（含 `go.mod`/`go.sum`）、18 个文件删除、1 个文件重命名 |

验证结果：

| 检查 | 结果 |
|------|------|
| `go mod edit -json` 的 `Path` | PASS：`aim/aim-sdk-core` |
| `go list ./...` | PASS：68 个包全部解析 |
| `go build ./...` | PASS（exit 0） |
| `go vet ./...` | PASS（exit 0） |
| 旧 import 残留（`.go`/`go.mod`/脚本/文档，排除 `_output`、`vendor`、历史报告） | 0 处代码残留；仅在 `reports/network/`、`reports/quality/` 的**历史报告**中保留 12 处当时事实记录，未改历史报告 |

说明：

- `replace` 仍指向仓库内本地子模块（`github.com/aim-im/aim-protocol => ./third_party/aim-protocol`、`github.com/aim-im/aim-tools => ./third_party/aim-tools`），属独立子模块路径，不在本次改名范围；干净环境只需仓库自身即可复现构建。
- 不带域名的模块路径在本机 Go 工具链下合法可解析：`go list`/`build`/`vet`/`test` 全部按 `aim/aim-sdk-core/...` 解析，未依赖 GOPROXY 解析该路径。
- `test/cmd/groupcallprobe` 是独立嵌套模块（自身 `go.mod`），其内部 import 已同步为 `aim/aim-sdk-core/...`，但仍以 `replace` 指向父目录；该结构保持原样，未改。

## 2. 品牌清理

扫描口径：`OpenIM`/`Open-IM`/`OpenIM SDK`/`OpenIM Server`/`OpenIM-SDK-Core`/`YourIM`，覆盖 Go、TS/JS、YAML、Markdown、Shell、PowerShell、Dockerfile、CI。

已清理（当前产品标识层面）：

| 位置 | 处理 |
|------|------|
| `.github/workflows-disabled/`（14 个 OpenIM 社区自动化工作流） | 删除 |
| `docs/contrib/`（4 个上游贡献流程文档） | 删除 |
| `CONTRIBUTING.md`（原 425 行 OpenIM 贡献指南） | 整体重写为 AIM 闭源内部贡献指南（模块路径、门禁命令、分支与提交规范） |
| `docs/CHANGELOG.md`（原上游 changelog，含失效的 OpenIM release 链接） | 重写为 AIM 变更日志（`0.1.0-p7e.1` / `0.1.0-p7d.1` / `0.1.0`） |
| `.github/ISSUE_TEMPLATE/config.yml` | 移除 Slack / openim.io 链接，`blank_issues_enabled: false` |
| `.github/ISSUE_TEMPLATE/bug-report.yaml`、`other.yml` | 字段 `openim-sdk-version`→`aim-sdk-version`、`openim-server-version`→`aim-server-version`，删除 Discord 社区链接 |
| `.github/workflows/p7d-sdk.yml` | `git mv` → `platform-matrix.yml`，`name: AIM SDK Platform Matrix` |
| `README.md` / `README_zh-CN.md` | 版本行改为 `0.1.0-p7e.1` + 模块路径 `aim/aim-sdk-core` |
| `internal/third/log_test.go` | 负例日志名 `OpenIM.log.all` → `other.log.all` |
| 6 处测试密钥 `openIM123` | → `aim-test-secret`（`test/config.go`、`msgtest/config.go`、`msgtest/module/pressure.go`、`msgtest/manager_redact_test.go`、`msgtest/sdk_user_simulator/user.go`、`integration_test/internal/config/config.go`） |
| `msgtest/module/manager.go` | 测试管理员名 `openIMAdmin` → `aimAdmin` |
| `tools/changelog/changelog.go` | `repoOwner/repoName` → `aim-im/aim-core-sdk` |
| `internal/third/file/file_test.go` | 删除 6 行 `C:\Users\openIM\Desktop\...` 陈旧注释与硬编码路径，改为读 `AIM_TEST_UPLOAD_FILE`，未设置则 `t.Skip` |

必须保留（法律与溯源义务，未改动）：

- 128 处 `// Copyright © 2023 OpenIM SDK. All rights reserved.` 等原始版权头（分别统计为 124 + 4 处）。
- 根 `LICENSE`（AGPL-3.0），未改许可证、未改授权条款。
- `NOTICE`（记录来源版本 `v3.8.3-patch.15`）。
- `docs/UPSTREAM_PROVENANCE.md`、`docs/PROJECT_INDEPENDENCE.md` 中的来源叙述。
- `pkg/db/db_init.go`、`db_init_test.go` 中 `"OpenIM_"+BigVersion+"_*.db"` 旧库名：迁移兼容所需，改动会破坏老用户本地库升级。

待人工确认：

- 若需要进一步弱化上述版权头表述，须经法务确认，本轮未动。

## 3. 代码细节治理

| 问题 | 位置 | 处理 |
|------|------|------|
| 未初始化时把 `"unknown"` 当系统类型上报 | `bindings/unified/core.go` | 新增 `defaultSystemType()`：`js` 返回 `web`，其余返回 `runtime.GOOS` |
| 错误链信息无意义（`errs.New("nil")`） | `pkg/db/friend_model.go` | 改为 `errs.WrapMsg(errs.New("friendList is nil"), "BatchInsertFriend failed")` |
| 撤回消息人昵称硬编码 `"unknown"` | `internal/conversation_msg/revoke.go` | 置空并由上层按 `RevokerID` 解析 |
| 测试文件硬编码本机绝对路径与上传 token | `internal/third/file/file_test.go` | 改为环境变量 + 跳过策略（token 与 `http://203.56.175.233:10002` 仍保留在 integration 用例中，见遗留项） |

判定为**合法保留**、未强改：

- 服务端可能返回字符串 `"null"` 的防御性判断（`aim_sdk/invoke.go`、`pkg/network/http_client.go`、`internal/conversation_msg/callrecord_test.go`、`wasm/cmd/main.go`）。
- TypeScript 的 `undefined` 语义（`client.ts` 资源清理、`wasm-runtime.ts` 可选 handler）、`(...args: any[])` 外部事件签名、Go 的 `nil` 判断、SQL `NULL`。
- 注释中解释历史兼容行为的 `legacy`/`deprecated` 表述（`legacyadapter` 包名即产品概念，不改）。
- `TODO/FIXME` 73 处，集中在 `aim_sdk/em.go`(43)、`message_check.go`(6)、`msg_sender.go`(5) 等历史注释；本轮不做批量清理，避免引入无意义 diff。

## 4. 工程标准化

- 目录结构：未做大范围移动（`aim_sdk/`、`bindings/`、`capi/`、`internal/`、`pkg/`、`rtc/`、`storage/`、`wasm/`、`tools/`、`e2e/`、`test/`、`docs/`、`build/`、`artifacts/` 职责保持现状），F7-E 已建立的边界未改。
- 配置与构建：`Makefile`、`.golangci.yml` 的 import/模块引用同步；构建产物路径与命名未改。
- CI：保留 `platform-matrix.yml`（原 p7d-sdk）与其余 AIM 工作流；删除 14 个 OpenIM 社区自动化工作流。
- 文档：`docs/platform/AIM_PLATFORM_SUPPORT_MATRIX.md` 能力矩阵补齐 14 项能力 × 5 平台（`tools/consistency/check.mjs` 强校验项）；`docs/platform/AIM_SDK_RELEASE_GUIDE.md` 工作流引用更新；`docs/AIM_RTC_CORE.md`、`docs/architecture/AIM_CLIENT_IM_RTC_ARCHITECTURE.md` 路径同步。
- 依赖：未升级任何依赖。`go.mod`/`go.sum` 中 `go-cmp 0.6→0.7`、`protobuf 1.35.1→1.36.12` 属**本轮之前已存在的用户工作区修改**，随本次提交一并入库，未新增变更。
- 生成代码：`tools/genprotocol`、`tools/geninvoke` 的 import 已同步，生成物未手改。

## 5. 测试结果

| 检查 | 结果 | 说明 |
|------|------|------|
| `go build ./...` | PASS | exit 0 |
| `go vet ./...` | PASS | exit 0 |
| `go build ./wasm/...`（GOOS=js GOARCH=wasm） | PASS | exit 0 |
| `go test ./...`（`-p 2`，缓存/临时目录置于 D 盘） | 部分 PASS | 24 个包 `ok`；`storage/sqlite` 3 个用例 FAIL |
| `go test -race ./...` | BLOCKED | 本机 `cc1.exe: 64-bit mode not compiled in`，CGO/race 不可用 |
| `storage/sqlite` 3 用例 | BLOCKED | `go-sqlite3 requires cgo`，`CGO_ENABLED=0` 下为 stub；与本次改动无关（同族 `pkg/db` 用例 `ok`） |
| C ABI / DLL 构建与 Smoke | BLOCKED | 需 CGO，本机不可用；最近一次有效结果为 F7-E 记录，本轮未伪造通过 |
| Web `npx tsc -p tsconfig.json` | PASS | exit 0 |
| Web `node --test test/*.test.mjs` | PASS | 7 pass / 0 fail |
| Web `scripts/check-protocol.mjs` | PASS | 41 方法一致 |
| 六端协议一致性 `tools/consistency/check.mjs` | PASS | `CONSISTENCY OK`：web/RN/iOS/Android/Flutter 各 41/41 方法、22/22 错误码、31/31 事件；go-spec 41/22 |
| 浏览器 E2E `scripts/browser-e2e.mjs` | NOT RUN | 本轮未重跑（F7-E 为 `BROWSER E2E PASS`） |
| Web RTC E2E `scripts/rtc-e2e.mjs` | NOT RUN | 本轮未重跑（F7-E 为 `WEB RTC E2E PASS`，38 项检查） |
| iOS/Android/Flutter/RN 构建 | NOT RUN | 本机无 Swift/Xcode/Dart/Flutter/Gradle/NDK |

未将任何未执行项标记为通过。

## 6. 变更记录

- 修改：259 个受控文件（Go 源码 import、`go.mod`/`go.sum`、`Makefile`、`.golangci.yml`、README、docs、ISSUE 模板、`tools/*`、测试/示例/探针代码）。
- 删除：18 个文件（`.github/workflows-disabled/` 14 个、`docs/contrib/` 4 个），均为 OpenIM 社区流程文件。
- 重命名：`.github/workflows/p7d-sdk.yml` → `.github/workflows/platform-matrix.yml`。
- 新增：本报告与汇总报告（`reports/`）。
- Git 提交：`ba507181` `refactor(sdk): unify Go module path to aim/aim-sdk-core and clean OpenIM branding`（273 项：259 改 + 18 删 + 1 重命名）；本报告随报告提交入库。未推送远程、未创建 tag/Release。
- 保留的用户未提交内容（未暂存、未改动）：`docs/AIM_V1_COMPATIBILITY_MATRIX.md`、`docs/PROTOCOL_COMPATIBILITY.md`、`docs/upstream/README.openim.en.md`、`docs/upstream/README.openim.zh-CN.md` 的删除；`artifacts/`、`docs/UNIFIED_SDK_*.md`(3)、`examples/unified/`、`reports/unified-*.log`(2)、`scripts/e2e-unified-rtc.sh`、`sdk.tar.gz`、`third_party/aim-protocol/brandtest/` 未跟踪文件。

## 7. 遗留问题

1. `storage/sqlite` 用例需要 CGO：需在具备 CGO 的 Linux/macOS 环境执行 `go test ./storage/sqlite` 与 `go test -race ./...`。
2. C ABI/WASM 产物的真实构建与 smoke：本机 CGO 不可用，需在 CI 或 Linux 主机补齐。
3. 浏览器/Web RTC E2E 本轮未重跑：需服务端容器在线后执行 `node scripts/browser-e2e.mjs`、`node scripts/rtc-e2e.mjs`。
4. `internal/third/file/file_test.go` 仍保留一个历史上传 token 与 `http://203.56.175.233:10002`（integration 用例），是否清除需确认该环境是否仍在使用。
5. `go.mod` 中的依赖微升级属用户既有改动，本次一并提交；如需回退到 P7-E 版本需单独决策。
6. `gofmt -l` 在本机不可作为门禁：`core.autocrlf=true` 使工作区为 CRLF，`gofmt -l` 会把几乎全部文件判为未格式化；仓库缺 `.gitattributes` 统一 EOL，建议后续统一（本轮未改，避免全库 diff）。
7. `reports/` 下的 F7-E 历史报告仍引用旧模块路径与旧工作流名，属历史记录，未回改。
