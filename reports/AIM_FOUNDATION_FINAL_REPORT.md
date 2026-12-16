# AIM FOUNDATION 统一验收报告

状态：**AIM_FOUNDATION_PARTIAL_WAITING_FOR_ACCEPTANCE**

本报告合并两项工作：双仓库标准化收尾 + SDK 本地存储安全体系闭环。所有结论以本轮真实执行结果为准；未执行项明确标记 NOT RUN / BLOCKED，不以静态检查冒充运行验证。

## 1. 环境恢复

| 项目 | 结果 | 证据 |
| --- | --- | --- |
| CGO（Windows amd64） | **恢复** | 安装 x86_64-w64-mingw32 GCC 16.2.0（MinGW-w64 UCRT）到 `D:\temp\im\tools\mingw64`；`gcc -dumpmachine` = x86_64-w64-mingw32；此前的 `cc1.exe: 64-bit mode not compiled in` 已消失 |
| 临时目录/磁盘 | 已迁移 | `TMP/TEMP` 指向 `D:\temp\im\.tmp-gcc`（C 盘仅剩 0.02 GB，是此前链接失败的直接原因） |
| SQLite 驱动 | 真实编译通过 | `go-sqlite3` 在 CGO 下编译，`storage/sqlite` 用例由 BLOCKED 转为 **PASS** |
| Docker daemon | **仍不可用（BLOCKED）** | `com.docker.service` 为 Stopped；已尝试启动 Docker Desktop，无桌面会话拉起；`docker version` 仍挂起 |

## 2. 仓库标准化

- SDK：模块路径 `aim/aim-sdk-core`，68 包，旧 import 残留 0。
- Server：模块路径 `aim/aim-server`，97 包，旧 import 残留 0；本轮把 **224 个"纯模块路径替换"文件**单独提交（`8ed6cc0a`），判定规则见 `aim-work/split-module-commit.ps1`：工作区内容必须等于 HEAD 内容做反向替换后的结果，任何夹带其它语义改动的文件一律不暂存。
- Server 仍有 **141 项**工作区差异（用户 WIP、删除、未跟踪文件，以及 17 个与替换重叠的文件），全部保持未暂存。
- 六端协议一致性未在本轮重跑（上一轮 41/41、22/22、31/31 通过）；本轮未改协议文件。

## 3. Git 记录

| 仓库 | 提交 | 内容 |
| --- | --- | --- |
| SDK | `ba507181`、`3bd925fd` | 标准化主体 + 治理报告（前序） |
| SDK | `e97595ba`、`79817ca5`、`a1225cc5` | localstore / Web 注册表 / 报告说明（前序） |
| SDK | `1130e3ca` | 本轮：资源信封加密、CacheManager、DownloadManager、DPAPI、OPFS/persist、测试与凭据清理 |
| Server | `ca9e0f3f` | 标准化报告（前序） |
| Server | `8ed6cc0a` | 224 文件纯模块路径提交 |
| Server | `eb0f7c8b` | 明文密钥整改 + fail-fast 校验 + `.env.example` |
| Server | `82b732d0` | 凭据校验测试 |

## 4. 密钥与凭据整改

- `config/aim-rtc.yml`：`livekitAPISecret` 清空，改由 `AIMENV_AIM_RTC_LIVEKITAPISECRET` 注入。
- `config/object-storage.yml`：`secretAccessKey: aim12345` 移除，改由 `AIMENV_OBJECT_STORAGE_SECRETACCESSKEY` 注入。
- `config/aim-push.yml` 的 `masterSecret` 审计结果为**空值**（并非泄漏），新增校验：`enable` 指定厂商却缺 secret 时拒绝启动。
- 加载即校验：`pkg/common/config/load_config.go` 在 Unmarshal 后调用 `ValidateSecurity()`，缺失密钥直接返回错误；`pkg/common/cmd/root.go` 的校验钩子已回退，避免触碰用户 WIP。
- SDK：`internal/third/file/file_test.go` 的历史 Token 与 `http://203.56.175.233:10002` 全部删除，改为 `AIM_TEST_API_ADDR / AIM_TEST_USER_ID / AIM_TEST_USER_TOKEN` 注入并缺省跳过；`third_party/aim-tools` 测试密钥 `openIM123` → `aim-test-secret`。
- 日志脱敏：`reports/AIM_P7E_WEB_RTC_BROWSER.log` 中 8 处 JWT 替换为 `<redacted-token>`。
- **Git 历史仍包含旧 Token/密钥**（曾提交过），因此必须**轮换**：LiveKit API Secret、RustFS 密钥、历史测试 Token 均应视为已泄漏。仅删除当前文件不等于完成整改。

## 5. 本地存储安全体系

### 5.1 LocalAccountID / AccountRegistry（已闭环，前序已验）

UUIDv4 小写、100 并发单值、重启稳定、AES-256-GCM 注册表、AAD 绑定、原子写、锁文件、篡改返回 `ErrRegistryCorrupt`、目录 0700、路径全小写、删除不误删。本轮注册表密钥源切换为 **Windows DPAPI**，上述测试全部在新密钥源下重跑通过。

### 5.2 资源加密（本轮）

- 新容器 v2：**每资源随机 32 字节 DEK**，DEK 由账号密钥 AES-256-GCM 包装；分块 64 KiB；AAD 绑定 `resourceID + chunkIndex`。
- 已验证：同一资源两次封装头部不同（DEK 独立）、错误账号密钥 → `ErrResourceAuth`、资源 ID 互换被拒、篡改被拒、截断被拒、450 KB 多块往返一致。
- 与原语相比补上了元数据：资源 ID、明文大小、分块大小、包装 DEK，并在解密后校验明文总长。
- **未接入真实上传/媒体读取链路**：`internal/third/file` 与消息附件仍走明文对象存储；"上传即加密"会改变服务端 RustFS 对象语义与 E2EE 边界，需产品决策，故保持 BLOCKED。

### 5.3 CacheManager（本轮，可用）

LRU + 容量上限 + TTL + 命中/淘汰统计 + Pin 保护 + 账号隔离 + 索引持久化 + 重启重建；`PurgeAccount` 只清 cache，不触碰 `resources/`（已有测试断言）。缓存键用 SHA-256 文件名，避免明文 ID 出现在目录名。

### 5.4 DownloadManager（本轮，可用）

状态机 `NOT_STARTED/DOWNLOADING/PAUSED/COMPLETED/FAILED/CANCELLED`；`.part` 断点续传、暂停/恢复/取消/重试、按 ResourceID 幂等去重（20 并发 Start 只触发 1 次 Fetch）、下载前磁盘余量检查、流式解密 + 长度校验 + SHA-256 校验、临时文件原子改名、完成后删除 `.part`（Windows 上先关闭句柄再 unlink）。测试覆盖暂停-续传-完成全链路。

### 5.5 数据库加密（**BLOCKED**）

现状仍是普通 SQLite（`mattn/go-sqlite3` + gorm），**文件可被任意 SQLite 工具直接读取**，不能宣称数据库已加密。

- 本轮已恢复 CGO，使 SQLCipher 具备可行性，但尚未引入并验证：驱动替换会影响 C ABI、WASM 与各平台绑定，需要一次性评估。
- 账号密钥、`PRAGMA key` 注入点、WAL/SHM 处理、错误密钥拒绝、密钥轮换均未实现。
- 结论：数据库加密 = 未完成；注册表加密 ≠ 数据库加密 ≠ 资源加密 ≠ E2EE，四者不得混用。

### 5.6 Web 存储

- `aim_system` 加密注册表、HMAC 用户索引、不可导出 CryptoKey 保持前序实现。
- 本轮新增：`navigator.storage.persist()` 申请与 `persisted()` 探测、`estimate()` 配额上报、OPFS `aim/accounts/<localAccountId>/resources` 目录创建、`storageStatus()` 暴露真实结果；拒绝/不支持/异常均如实记录，不伪装成功。
- Node 测试 14 项 PASS（含 4 项新增）；**真实浏览器、多标签页、配额耗尽、清站点数据：NOT RUN**。
- 未把 IndexedDB 逻辑库名当作文件系统目录宣传；OPFS 目前只用于资源目录，未承载 SQLite VFS。

### 5.7 平台密钥保护

| 平台 | 状态 |
| --- | --- |
| Windows | **已实现并实测**：DPAPI（`CryptProtectData/CryptUnprotectData`，用户作用域，UI 禁止），密钥文件不含明文，跨实例稳定，不同 name 隔离 |
| macOS / iOS | NOT RUN：需 Keychain 绑定桥接，未注入前回落 0600 文件（降级） |
| Android | NOT RUN：需 Keystore 桥接（无 NDK/Gradle 环境） |
| Linux | NOT RUN：Secret Service 客户端未实现 |
| Web | CryptoKey 存于 IndexedDB（前序），本轮补充 persist/OPFS 状态上报 |

## 6. 跨平台测试矩阵

| 平台 | 构建 | 存储 | 加密 | 多账号 | 资源读写 |
| --- | --- | --- | --- | --- | --- |
| Windows | PASS（build/vet/test/race/C ABI DLL/WASM） | PASS | PASS（注册表/资源/DPAPI） | PASS | PASS（下载管理器件） |
| Linux | NOT RUN（仅 `_output` 二进制为前序产物） | NOT RUN | NOT RUN | NOT RUN | NOT RUN |
| macOS | NOT RUN（无工具链） | NOT RUN | NOT RUN | NOT RUN | NOT RUN |
| iOS | NOT RUN | NOT RUN | NOT RUN | NOT RUN | NOT RUN |
| Android | NOT RUN | NOT RUN | NOT RUN | NOT RUN | NOT RUN |
| Web | PASS（tsc 0，Node 14 项） | PASS（IndexedDB/persist/OPFS 模拟） | PASS（WebCrypto） | PASS（注册表隔离） | NOT RUN（真实浏览器） |

## 7. 测试结果汇总（本轮真实执行）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（SDK，CGO=1） | PASS |
| `go vet ./...`（SDK） | PASS |
| `go test ./...`（SDK） | **全 PASS**（含 `storage/sqlite`，无 BLOCKED 包） |
| `go test -race ./localstore ./pkg/db ./storage/...` | PASS |
| `go build -buildmode=c-shared ./capi` | PASS（生成 DLL） |
| `GOOS=js GOARCH=wasm go build ./wasm/...` | PASS |
| Web `tsc --noEmit` | PASS（0 错误） |
| Web `node --test test/*.test.mjs` | 14 PASS / 0 FAIL |
| Server `go build -p 2 ./...`（CGO=1） | PASS |
| Server `go test ./pkg/common/config ./pkg/common/cmd ./internal/rtc` | PASS |
| Server Docker integration/E2E/镜像 | BLOCKED（daemon 不可用） |
| SDK+Server 运行时联调 | NOT RUN（依赖 Docker 服务栈） |

## 8. 未完成项与人工决策

1. **数据库加密方案**：SQLCipher（需 CGO，已可用）vs `modernc` 系加密 vs 其他；切换驱动会牵动 C ABI/WASM/平台绑定。
2. **资源加密接入边界**：是否接受"上传即密文"（改变 RustFS 对象语义、影响服务端预览/审核），还是仅本地落盘加密。
3. **Server 17 个重叠文件**如何处理：先由用户提交 WIP，再单独提交替换；本轮已把 224 个可安全拆分文件入库。
4. **凭据轮换**：Git 历史中的 LiveKit Secret、RustFS 密钥、测试 Token 需在对应系统侧轮换。
5. **平台桥接**：macOS/iOS Keychain、Android Keystore、Linux Secret Service 需各端绑定层注入 `SetKeyProvider`。
6. `LegacyDatabaseName` 与旧 Web 库名仍可能含历史 UserID，清理策略待定。
7. Docker daemon 恢复后需补跑 integration/E2E/镜像/联调。

## 9. 结论

- 仓库标准化：**收尾完成**（Server 仍有用户 WIP，按约束保留）。
- 凭据安全：**仓库内明文已清除 + 缺失即失败**；历史泄漏需轮换。
- 本地存储：账号隔离、注册表加密、资源信封加密、缓存与下载管理、Windows DPAPI、Web persist/OPFS **已落地并有测试**。
- 数据库加密、真实浏览器验证、非 Windows 平台、Docker 联调 **未完成**。

因此最终状态为 **AIM_FOUNDATION_PARTIAL_WAITING_FOR_ACCEPTANCE**，不满足 COMPLETE 的全部条件。
