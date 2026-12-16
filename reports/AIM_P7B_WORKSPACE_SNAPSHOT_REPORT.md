# AIM P7-B 工作区快照与 Git 基线固化报告（P7-B-R2）

| 项目 | 值 |
|---|---|
| 源仓库 | `D:\temp\im\workspace\aim-core-sdk` |
| 分支 / 基线 HEAD | `quality/code-audit` / `ceea3aea`（提交前） |
| 快照目录 | `D:\temp\im\workspace\aim-core-sdk-snapshots\P7B_20261216_102541` |
| 快照元数据目录 | `D:\temp\im\workspace\aim-core-sdk-snapshots\_meta_P7B_20261216_102541` |
| 快照规模 | 4461 个文件 / 179.4 MB（含 `.git` 3674 个文件 / 105 MB） |
| 校验结果 | 文件数一致、**SHA-256 0 处不一致**、`.git` 元数据完整 |
| Git 基线 | 8 个语义化小步提交（`e8014ef4` … `3aa8c16c`），仅包含 P7-B/R 内容 |
| 用户既有工作 | 39 项仍为未提交状态（15 M + 4 D + 20 ??），内容零改动 |

## 1. 快照范围与方法

- 复制方式：`robocopy /E /COPY:DAT /R:1 /W:1 /NFL /NDL /NJH /NJS /NP`，**未排除任何路径**。
- 覆盖内容：完整工作区（已跟踪文件 + 未跟踪文件 + 未提交修改 + 新增 `client/`、`core/`、`event/`、`storage/`、`transport/`、`legacyadapter/` 目录）、`.git` 全量（HEAD/index/refs/logs/objects）、本地数据库与测试数据、P7-B 报告与设计文档、构建产物。
- 排除项：**无**。`artifacts/`（7 文件 / 69 MB）、`sdk.tar.gz`、`reports/*.log` 均按"先识别用途、不得直接排除"的要求完整保留（用途见 §5 分类表 D 类）。
- 目录名按当前时间生成：`P7B_YYYYMMDD_HHMMSS`。

## 2. 快照校验结果

| 校验项 | 结果 |
|---|---|
| 快照目录存在 | 是 |
| 源/目标文件数 | 4461 / 4461，`MISSING_IN_DST=0`、`EXTRA_IN_DST=0` |
| 关键文件 SHA-256 | `HASHED=4461`、`HASH_MISMATCH_COUNT=0` |
| `.git` 元数据 | `.git\HEAD`、`.git\index`、`.git\refs`、`.git\logs` 均存在且完整 |
| 原有未提交修改仍在 | 是（提交前 `git-status-pre-commit.txt` 共 54 项） |
| P7-B 新增目录完整 | `core/`、`event/`、`transport/`、`storage/`、`client/`、`legacyadapter/` 关键文件均在校验清单内 |
| 报告与测试结果完整 | 5 份 P7-B 文档 + 2 个 golden（`p7b_public_api.golden.txt` 140 行、`p7b_invoke_registry.golden.txt` 128 行） |

元数据文件（`_meta_P7B_20261216_102541`）：

| 文件 | 大小/行数 | 用途 |
|---|---|---|
| `SHA256SUMS.txt` | 528778 B / 4461 行 | 全量校验清单（`hash  relpath`） |
| `git-status-pre-commit.txt` | 1616 B | 提交前 `git status --short` |
| `git-head.txt` / `git-branch.txt` / `git-log-5.txt` | — | 基线定位 |
| `git-diff-pre-commit.patch` | 52472 B | 提交前完整工作区 diff |
| `git-diff-staged-pre-commit.patch` | 0 B | 证明提交前暂存区为空 |

校验脚本：`verify_snapshot.ps1`（文件数 + 哈希 + 关键路径）。

## 3. 文件级归属清单（提交前 54 项 + 本轮新增）

| 类别 | 含义 | 文件 |
|---|---|---|
| **A** | P7-B / P7-B-R 新增（本轮提交） | `core/`（全部）、`event/`（全部）、`transport/`（全部）、`storage/`（全部）、`client/`（11 文件）、`legacyadapter/`（2 文件）、`aim_sdk/delegate.go`、`aim_sdk/p7b_compat_test.go`、`aim_sdk/p7br_delegate_test.go`、`aim_sdk/testdata/`（2 golden）、`rtc/token_source_p7b_test.go`、`docs/AIM_P7B_*.md`（3）、`reports/AIM_P7B_*.md`（前序 2 + 本轮 6）、`e2e/p7br/main.go` |
| **B** | P7-B 修改的既有文件（本轮提交，仅 P7-B 内容） | `pkg/network/http_client.go`（改 `transport.NewStdHTTPClient`，池参数逐项保留）、`internal/third/file/upload.go`（同上）、`rtc/client.go`（**仅 P7-B 片段**：`TokenSource` + `WithTokenSource` + `post()` 每请求取 token 与 401/1501/1502/1507 刷新重试）、`aim_sdk/init_login.go`（读状态委托分支）、`aim_sdk/userRelated.go`（`LoginMgr` 加 `delegate`/`delegateMu`） |
| **C** | P7-B 开始前已存在的用户工作（**保持未提交、内容零改动**） | 15 项 M：`README.md`、`go.mod`、`go.sum`、`internal/conversation_msg/conversion.go`、`pkg/constant/constant.go`、`pkg/converter/conversation.go`、`rtc/client.go` 的 1801–1813 错误码改造、`rtc/client_test.go`、`rtc/engine.go`、`rtc/events.go`、`rtc/manager.go`、`rtc/manager_test.go`、`rtc/state.go`、`sdk_struct/sdk_struct.go`、`third_party/aim-protocol/constant/constant.go`；4 项 D：`docs/AIM_V1_COMPATIBILITY_MATRIX.md`、`docs/PROTOCOL_COMPATIBILITY.md`、`docs/upstream/README.openim.en.md`、`docs/upstream/README.openim.zh-CN.md`；20 项 ??: `platform/`、`examples/unified/`、`docs/UNIFIED_SDK_ARCHITECTURE.md`、`docs/UNIFIED_SDK_RTC_AND_PLATFORM.md`、`docs/UNIFIED_SDK_TEST_REPORT.md`、`rtc/group*.go`（4）、`rtc/token_watch.go`、`rtc/phase5_events_test.go`、`internal/conversation_msg/callrecord_test.go`、`pkg/converter/callrecord_test.go`、`scripts/e2e-unified-rtc.sh`、`test/cmd/` |
| **D** | 与 P7-B 无关的构建产物/日志（保留未提交） | `artifacts/`（7 文件 / 69 MB）、`sdk.tar.gz`、`reports/unified-recv-b.log`、`reports/unified-send-a.log`、`third_party/aim-protocol/brandtest/` |
| **待确认** | 归属无法独立判定 | `platform/`：内容为统一 SDK 的平台适配层，P7-B 的 `client` 依赖它，但无提交历史可证其产生阶段 → 按 C 处理并在此登记 |

分类依据：文件是否在 `ceea3aea` 之后新建、diff 的 hunk 内容是否只含 P7-B 语义、以及是否存在可独立证实的既有工作痕迹（如 RTC 错误码改造、UNIFIED_* 文档系列）。

## 4. Git 基线（R2.2）

### 4.1 提交计划与结果

| # | 提交 | 内容 | 文件数 |
|---|---|---|---|
| 1 | `e8014ef4` `feat(core): 新增统一 Core（生命周期/TokenProvider/Device/Config/Logger/Error）与平台边界门禁` | `core/` | 860+ 行 |
| 2 | `34ae90e8` `feat(event): EventBus 改为有界异步分发并补齐背压/隔离/FIFO 测试` | `event/` | — |
| 3 | `33e9f1cf` `feat(transport): 统一 HTTP Transport 并复用连接池（RTC 信令接入 TokenSource 刷新）` | `transport/` + `pkg/network/http_client.go` + `internal/third/file/upload.go` + 已暂存的 `rtc/client.go` P7-B 片段 | 4 |
| 4 | `6d1c66f9` `feat(storage): 新增 Storage 抽象与内存/SQLite 实现及契约测试` | `storage/` | 6 |
| 5 | `b9f8afcb` `feat(client): 新增独立 Client 运行时装配、IM/RTC 门面与实例级 Invoke 调度` | `client/`（含 `invoke.go`、`im.go` 的 `InvokeWith`、`p7br_invoke_test.go`） | 11 |
| 6 | `53855027` `test(aim_sdk): 冻结 136 API 签名与 Invoke 注册表 golden 快照` | `aim_sdk/p7b_compat_test.go`、`aim_sdk/testdata/`、`rtc/token_source_p7b_test.go` | 4 |
| 7 | `1d3fc9e1` `feat(legacyadapter): Legacy Adapter 委托钩子（opting-in，旧 API 语义不变）` | `aim_sdk/delegate.go`、`aim_sdk/p7br_delegate_test.go`、`aim_sdk/init_login.go`、`aim_sdk/userRelated.go`、`legacyadapter/` | 6 |
| 8 | `3aa8c16c` `docs(p7b): 新增 P7-B 接口设计、136 API 映射、测试说明与阶段报告` | `docs/AIM_P7B_*`（3）、`reports/AIM_P7B_CLIENT_CORE_REFACTOR_REPORT.md`、`reports/AIM_P7B_PRECHECK_REPORT.md` | 5 |

累计：`ceea3aea..HEAD` 共 **48 文件、+8940 / -52**。

### 4.2 混合文件隔离（`rtc/client.go`）

该文件同时含 P7-B 改动与前序未提交的 1801–1813 错误码改造，且两者在 diff 中被合并进同一 hunk（`@@ -94,44 +114,88 @@`），不能按 hunk 切分。采用内容级隔离：

1. 取 `git show HEAD:rtc/client.go` 作为基线（LF）；
2. 工作区文本归一化 CRLF→LF；
3. 以 `func mapServerError(` 为分界，构造"工作区 P7-B 部分 + HEAD 的 `mapServerError` 尾部"作为目标索引内容；
4. `git hash-object -w --path=rtc/client.go <临时文件>` 得 blob `a2252e66…`；
5. `git update-index --cacheinfo 100644,<blob>,rtc/client.go` 精确写索引，**工作区文件未被改动**。

结果：`git diff --cached` 只含 4 个 P7-B hunk（+75/−29）；`git diff` 只剩 1 个 hunk（1801–1813 错误码），前序工作完整留在工作区未提交。

### 4.3 提交后验证

| 校验 | 结果 |
|---|---|
| `git log --oneline -8` | 8 个提交与表一致 |
| 工作区完整性 | 以快照 `SHA256SUMS.txt` 复核 4461 个文件：**4456 个非 `.git` 文件逐字节一致** |
| 差异文件 | 仅 5 个 Git 元数据：`.git/COMMIT_EDITMSG`、`.git/index`、`.git/logs/HEAD`、`.git/logs/refs/heads/quality/code-audit`、`.git/refs/heads/quality/code-audit` |
| 用户既有工作 | `git status --short` 剩余 39 项（15 M + 4 D + 20 ??），与 C 类清单一致 |
| 软/硬重置 | **未执行** `reset --hard` / `clean -fd` / `checkout .` / `restore .`；未切换分支 |

## 5. 已知限制与风险（如实记录）

1. **提交点不保证独立可编译**：`client/` 依赖仍未提交的 `platform/`（C 类），因此 `b9f8afcb` 单点 checkout 无法构建；只能在完整工作区内验证。要获得"自洽基线"，需要用户确认 `platform/` 是否纳入提交。
2. **CRLF 归一化**：`core.autocrlf=true`，所有提交伴随 `LF will be replaced by CRLF` 警告；内容未受影响（索引为 LF）。
3. **快照时间点**为提交前，未包含本轮新增的 6 份报告与 `e2e/p7br`；这批文件在提交后才生成，已随第 9 个提交入库（见验收报告）。
4. **`rtc/client.go` 索引内容与工作区不一致**：这是刻意设计的隔离结果，后续提交 1801–1813 改造时会自然收敛。
5. **快照不替代备份策略**：仅证明"某一时刻可完整恢复"，未做异地副本与保留策略。
