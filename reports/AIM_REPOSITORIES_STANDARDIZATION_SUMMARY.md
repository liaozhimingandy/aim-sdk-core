# AIM 双仓库工程规范化总报告

- SDK：`D:\temp\im\workspace\aim-core-sdk`（分支 `quality/code-audit`）
- Server：`D:\temp\im\workspace\aim-server`（分支 `main`）
- 治理日期：2026-12-16
- **最终状态：`AIM_REPOSITORIES_STANDARDIZATION_PARTIAL_WAITING_FOR_ACCEPTANCE`**

使用 PARTIAL 的原因只有两条环境阻断，均非代码缺陷：

1. 本机 CGO 不可用（`cc1.exe: 64-bit mode not compiled in`）→ `storage/sqlite` 用例、`-race`、C ABI/DLL 构建无法执行。
2. Docker daemon 无响应（`docker version` 挂起）→ Server `test/integration`、`test/e2e`、镜像构建、服务启动回归、跨仓库登录/IM/RTC 运行时回归无法执行。

除此之外的全部目标均已达成并验证。

## 1. 模块路径治理（双仓库）

| 仓库 | 修改前 | 修改后 | 替换规模 | 解析结果 |
|------|--------|--------|----------|----------|
| SDK | `github.com/aim-im/aim-core-sdk/v3` | `aim/aim-sdk-core` | 243 文件 / 656 处 | `go list` 68 包 PASS |
| Server | `github.com/aim-im/aim-server/v3` | `aim/aim-server` | 287 文件 / 27560 处 | `go list` 97 包 PASS |

- 两仓库 `go.mod` 的 `module` 行已确认为 `aim/aim-sdk-core`、`aim/aim-server`；`go mod edit -json` 返回的 `Path` 一致。
- 全部内部 import 统一为 `aim/aim-sdk-core/...`、`aim/aim-server/...`。代码/配置/脚本/文档中的旧路径残留：SDK 0（历史报告 12 处为当时事实记录）、Server 0。
- 未擅自改为 `github.com/aim-im/...` 或 `github.com/aim/...`；旧路径在脚本、CI、Dockerfile、生成器模板、跨语言绑定、README/架构文档中已同步。
- `replace` 维持仓库内本地子模块（`third_party/aim-protocol`、`third_party/aim-tools`），干净环境仅凭仓库自身即可解析，无本地偶然目录依赖。
- 两仓库互不依赖对方模块：`go.mod` 中不存在交叉引用，无路径污染。

## 2. 品牌清理（双仓库）

- SDK：删除 14 个 OpenIM 社区工作流 + 4 个上游贡献文档；重写 `CONTRIBUTING.md`、`docs/CHANGELOG.md`、3 个 ISSUE 模板；`p7d-sdk.yml` → `platform-matrix.yml`；清理 Go 侧测试密钥 `openIM123`、`openIMAdmin`、日志负例名、changelog 工具仓库地址、`C:\Users\openIM\...` 硬编码路径。
- Server：Go 源码品牌命中 0；工作流名、环境变量前缀 `AIMENV_*` 已为 AIM；修正 README 中不存在的镜像入口 `aim-mage` → `aim-msggateway`，补模块路径，修文档链接，重建坏软链 `CHANGELOG.md`。
- 保留（法律/溯源义务）：SDK 128 处原始版权头、AGPL-3.0 `LICENSE`、`NOTICE`、`docs/UPSTREAM_PROVENANCE.md`/`PROJECT_INDEPENDENCE.md` 来源叙述、`pkg/db` 旧库名（迁移兼容）；Server 的 Apache 版权头、`NOTICE`、`assets/LICENSE`、artifacts 历史产物。
- 未改任何许可证，未把第三方代码标记为 AIM 原创，未擅自删除第三方版权声明。

## 3. 代码细节治理

真正修复（SDK）：

| 问题 | 修复 |
|------|------|
| 未初始化上报 `SystemType = "unknown"` | 新增 `defaultSystemType()`（web/GOOS） |
| `errs.New("nil")` 无意义错误 | 改为 `errs.New("friendList is nil")` + 上下文 |
| `revokerNickname = "unknown"` | 置空，由上层按 RevokerID 解析 |
| 测试硬编码本机绝对路径 | 改为 `AIM_TEST_UPLOAD_FILE` + `t.Skip` |

合法保留：`"null"` 字面量防御判断、TS 的 `undefined`/`any` 语义、Go `nil`、SQL `NULL`、历史兼容注释；`TODO/FIXME` 73 处未批量清理。

## 4. 工程标准化

- 未新增框架、未改技术栈、未重排目录、未改服务职责与部署架构。
- 配置：字段名、环境变量前缀、默认值语义未变；未新增/删除配置项。
- CI：SDK 删除 14 个 OpenIM 社区工作流并重命名 1 个；Server 工作流名已是 AIM。
- 文档：README 双语、平台能力矩阵（14 能力 × 5 平台，`CONSISTENCY OK`）、CHANGELOG、贡献指南已对齐真实代码与真实服务名。
- 依赖：两仓库均未升级依赖。SDK `go.mod` 中 `go-cmp 0.7.0`、`protobuf 1.36.12` 属本轮之前用户既有改动，随治理提交入库，已在 SDK 报告中标注。

## 5. 测试结果（PASS / FAIL / BLOCKED / NOT RUN）

| 检查 | SDK | Server |
|------|-----|--------|
| `go build ./...` | PASS | PASS（`-p 2`） |
| `go vet ./...` | PASS | PASS |
| `go list ./...` | PASS 68 包 | PASS 97 包 |
| 单元测试 | PASS 24 包；`storage/sqlite` 3 用例 BLOCKED（需 CGO） | PASS 20 包；`test/integration`、`test/e2e` BLOCKED（Docker 不可用） |
| `-race` | BLOCKED（无 CGO） | BLOCKED（无 CGO） |
| WASM 构建（js/wasm） | PASS | — |
| C ABI / DLL | BLOCKED（无 CGO；最近有效结果见 F7-E） | — |
| Web `tsc` | PASS | — |
| Web 单测 | PASS 7/0 | — |
| Web 协议检查 | PASS 41 方法 | — |
| 六端一致性 `check.mjs` | PASS（41/41、22/22、31/31） | — |
| 浏览器 E2E / Web RTC E2E | NOT RUN（本轮未重跑，F7-E 曾通过） | — |
| 服务二进制重建 | — | PASS 13 个 |
| Docker 镜像 / 服务启动 | — | NOT RUN |
| iOS/Android/Flutter/RN 构建 | NOT RUN（本机无工具链） | — |

## 6. 联合验证

| 项 | 结果 |
|----|------|
| SDK 独立构建 | PASS |
| Server 独立构建 | PASS |
| 模块路径无交叉污染 | PASS（互不 import，`go.mod` 无对方依赖） |
| SDK 与 Server 协议一致 | PASS（`aim-protocol` 单一来源 + `check.mjs` 六端一致） |
| 登录 / IM 收发 / 历史 / 离线 / RTC 信令 / LiveKit Token / 群聊 / 多设备运行时回归 | **NOT RUN**（Docker daemon 无响应，服务未启动） |
| C ABI / WASM 入口兼容 | WASM 构建 PASS；C ABI BLOCKED |

未执行项不计为通过。

## 7. Git 状态

| 仓库 | 提交 | 内容 |
|------|------|------|
| SDK | `ba507181` | `refactor(sdk): unify Go module path to aim/aim-sdk-core and clean OpenIM branding`（273 项：259 改 + 18 删 + 1 重命名） |
| SDK | 报告提交 | 本报告与 SDK 报告 |
| Server | **未提交业务改动** | 287 个替换文件留在工作区；仅提交报告文件 |

- Server 不提交的原因：工作区有 138 项用户 WIP，其中至少 17 个文件同时含用户改动与本次 import 替换，无法安全分离。
- 用户未提交内容全部保留：SDK 的 4 个 docs 删除与 10 项未跟踪文件未暂存；Server 全部 WIP 未暂存。
- 未执行 `git reset --hard`、`git clean -fd`、`git checkout .`、`git add .`；未改写历史；未推送远程；未创建 Release；未改远程地址；未改许可证。

## 8. 遗留问题与待决策

1. 需在有 CGO 的 Linux/macOS 环境补跑：SDK `go test -race ./...`、`storage/sqlite`、C ABI/DLL 构建与 smoke。
2. 需恢复 Docker 服务后补跑：Server `test/integration`、`test/e2e`、镜像构建、服务启动与 IM/RTC 全链路回归。
3. 需用户决策：Server 287 个替换文件的分批入库方式。
4. 需用户决策：Server 三处明文密钥（`livekitAPISecret`、`secretAccessKey`、`masterSecret`）是否迁到环境变量/密钥管理。
5. 需用户决策：SDK `internal/third/file/file_test.go` 内遗留上传 token 与 `http://203.56.175.233:10002` 是否清除。
6. 需用户/法务确认：版权头表述若需进一步弱化，必须先审。
7. 建议后续：两仓库补 `.gitattributes` 统一 EOL（当前 `core.autocrlf=true` 使 `gofmt -l` 全量误报）；SDK `reports/` 历史报告中的旧模块路径属历史记录，未回改；Server `artifacts/` 旧产物可确认后删除。
