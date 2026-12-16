# AIM SDK 本地存储体系改造报告

- 仓库：`aim-core-sdk`，分支 `quality/code-audit`
- 范围：本地账号标识、目录/路径、注册表、数据库与 Web 存储命名、资源加密原语、日志脱敏
- **最终状态：`AIM_LOCAL_STORAGE_PARTIAL_WAITING_FOR_ACCEPTANCE`**

未使用 COMPLETE 的原因：数据库内容加密（SQLCipher）因本机无 CGO 无法实现和验证；资源加密尚未接入下载/媒体管线；缓存 LRU 与下载管理器未实现；Web 仅用 Node + fake-indexeddb 验证，未跑真实浏览器；macOS/iOS/Android/Linux 未在本机运行。

## 1. 现状审计（改造前）

| 项 | 改造前事实 | 问题 |
|----|-----------|------|
| 账号标识 | 无 LocalAccountID；数据库直接以服务端 UserID 命名 `AIM_<BigVersion>_<userID>.db`（旧版为 `OpenIM_<BigVersion>_<userID>.db`） | UserID 暴露在文件名；换版本号会换库；无账号注册表 |
| 目录结构 | 所有账号共用一个 `dataDir`，没有 `accounts/`、`resources/`、`cache/`、`downloads/`；`device_id` 也放在同一层 | 无账号隔离，无法区分持久资源与缓存 |
| 数据库 | 普通 SQLite，GORM 自动迁移；无加密、无独立密钥 | 明文落盘 |
| 资源/缓存/下载 | SDK 本身未定义资源目录与加密，依赖业务层自行处理 | 无统一契约 |
| Web 存储 | `aim-db-bridge.js` 使用 IndexedDB，库名 `AIM_v3_<userID>`，所有表同库，无注册表 | UserID 出现在浏览器库名；无账号隔离与加密 |
| 密钥 | 无 KeyProvider | 无法做任何本地加密 |
| 日志 | 登录日志输出 `userID` 和 `token`；数据库日志输出完整路径 | 凭据与身份泄漏 |

## 2. 新架构

- **LocalAccountID**：`crypto/rand` 生成小写 UUIDv4，只在首次创建账号空间时生成一次；`ValidateLocalAccountID` 拒绝非小写、非 v4 输入。
- **AccountRegistry**：`localstore.Registry`
  - 加密文件 `system/account_registry.db`（AES-256-GCM，AAD 固定），不落明文 UserID；
  - 进程内互斥 + `account_registry.db.lock` 跨进程互斥；临时文件 + `rename` 原子写；
  - `ResolveAccount` 幂等；文件损坏返回 `ErrRegistryCorrupt`，不会静默新建；
  - `ListAccounts` / `RemoveAccount` / `UpdateAccount`（记录 `LegacyDatabaseName`）。
- **Storage 路径**：`localstore.Paths`
  - 根：`dataDir` 已是 `aim` 则直接用，否则 `<dataDir>/aim`；空目录回退平台默认（Windows `%LOCALAPPDATA%/aim`、macOS Application Support、Linux XDG）。
  - 全部目录/文件小写：`accounts/<uuid>/aim.db`、`resources/{images,videos,audio,files,thumbnails,avatars}`、`cache/{previews,temporary}`、`downloads/`、`system/`。
  - 目录创建权限 `0700`。
- **数据库**：每账号 `aim.db`，路径由 `Store.PrepareDatabase` 统一给出；改造前的旧库（AIM/OpenIM 两种前缀、含 `-wal`/`-shm`）在首次登录时**整体移动**进新账号目录，不复制、不删除，并写入 `LegacyDatabaseName`。
- **密钥**：`KeyProvider` 接口 + `SetKeyProvider` 注入；默认 `FileKeyProvider`（`system/keys/*.key`，0600，明确为降级方案）。资源密钥 = SHA-256(`aim.resource.v1|` + 账号密钥 + LocalAccountID)。
- **资源加密原语**：`EncryptResourceFile` / `DecryptResourceFile`，AES-256-GCM、64 KiB 分块、每块独立 nonce、认证失败返回 `ErrResourceAuth`，可流式处理大文件。
- **Web**：`aim-db-bridge.js`
  - `aim_system` IndexedDB 存注册表与密钥；记录 AES-GCM 加密；索引值用 HMAC-SHA256(UserID)，不落明文；
  - AES 与 HMAC 密钥均为不可导出 `CryptoKey`，持久化在 `keys` 仓库；
  - 新账号库名 `aim_account_<uuid>`；已有 `AIM_v3_<userID>` 库被识别后继续使用（兼容旧数据，不迁移、不丢数据）；
  - 多标签页通过唯一索引兜底，冲突时回读已存在映射；
  - `AIMDBBridge.localAccountID()` / `databaseName()` 暴露本地标识（不含 UserID）。
- **日志**：登录日志去掉 token，UserID 只输出掩码（前 2 + `****` + 后 2）；数据库日志只输出新路径（路径本身不含 UserID）。

## 3. 代码修改清单

新增：

- `localstore/paths.go`、`platform_native.go`、`platform_js.go`、`uuid.go`、`keys.go`、`keys_native.go`、`registry_native.go`、`registry_js.go`、`store_native.go`、`resourcecrypt.go`
- `localstore/localstore_test.go`、`resourcecrypt_test.go`
- `wasm/js/aim-db-bridge.js`（Web 数据库桥的**源文件**，`packages/web/wasm/aim-db-bridge.js` 由 `build-wasm.mjs` 从它复制生成，生成物不入仓）
- `packages/web/test/account-registry.test.mjs`
- `docs/architecture/AIM_LOCAL_STORAGE_ARCHITECTURE.md`、本报告

修改：

- `pkg/db/db_init.go`：`NewDataBase` 改为经 `localstore` 解析账号并给出 `aim.db` 路径；删除旧的 UserID 命名与文件内迁移逻辑；新增 `LocalAccountID()` 访问器。
- `pkg/db/db_init_test.go`：改为验证新布局、旧库收养、重启后 ID 稳定、已有 `aim.db` 不被覆盖。
- `aim_sdk/userRelated.go`：登录日志脱敏（移除 token、UserID 掩码）。
- `wasm/js/aim-db-bridge.js`：注册表、密钥、账号库名、旧库兼容、诊断接口（先改源，再由 `scripts/build-wasm.mjs` 生成到 `packages/web/wasm/`）。

未修改：IM 协议、服务端接口、错误码、消息/Seq/离线机制、RTC/LiveKit 流程、公开 API 签名（`NewDataBase` 签名不变）。

## 4. 测试报告

| 测试 | 结果 | 说明 |
|------|------|------|
| UUIDv4 格式/唯一性（100 次） | PASS | `localstore` |
| 首次解析生成、二次复用、重启复用 | PASS | `TestResolveAccountIsStableAndIdempotent` |
| 100 并发只产生 1 个 LocalAccountID | PASS | 进程内并发 |
| 不同 UserID → 不同 LocalAccountID | PASS | |
| 注册表密文不含 UserID/明文结构 | PASS | 原始文件字节断言 |
| 注册表被篡改 → `ErrRegistryCorrupt`，不新建 | PASS | |
| 目录全小写 | PASS | |
| 删除账号不误删其他账号 | PASS | |
| 旧库收养（含 -wal/-shm）、重启 ID 不变 | PASS | `pkg/db` |
| 已有 `aim.db` 时不覆盖 | PASS | |
| 资源分块加密往返、密文无明文、错密钥/篡改均失败 | PASS | >64KiB 多块 |
| 每账号资源密钥不同 | PASS | |
| 密钥文件 0600 | SKIP（Windows 不校验 POSIX 位） | Linux/macOS 需补跑 |
| Web 账号 ID 稳定、库名不含 UserID、跨用户隔离 | PASS | Node + fake-indexeddb |
| Web 注册表加密落盘 | PASS | |
| Web 旧库 `AIM_v3_<userID>` 兼容 | PASS | |
| Go `go build ./...` / `go vet ./...` / wasm build | PASS | |
| Go `go test ./...` | 部分 PASS | 25 包 ok；`storage/sqlite` 3 用例 BLOCKED（需 CGO） |
| Web `tsc` | PASS | |
| Web `node --test test/*.test.mjs` | PASS | 10 pass / 0 fail（含 3 个新用例） |
| 真实浏览器（Playwright） | NOT RUN | 本轮未跑浏览器环境 |
| 多标签页并发（真实浏览器） | NOT RUN | 只有单进程 Node 验证 |
| 存储配额不足 / OPFS 降级 | NOT RUN | 未实现 OPFS |
| macOS / iOS / Android / Linux 实机 | NOT RUN | 本机无对应工具链/设备 |
| 数据库禁止普通 SQLite 读取 | NOT TESTED | 未启用加密，当前可被普通 SQLite 读取 |
| `-race` | BLOCKED | 本机无 CGO |

## 5. 安全评估

| 问题 | 结论 |
|------|------|
| UserID 是否暴露在目录名/库名 | 否。新路径只用 LocalAccountID；Web 库名 `aim_account_<uuid>`。**旧库名与注册表 `LegacyDatabaseName` 仍含旧 UserID，仅为兼容保留** |
| LocalAccountID 稳定性 | 是。登录/登出/重启/Token 刷新/重连均复用；并发解析单值 |
| AccountRegistry 是否加密 | 是。AES-256-GCM；索引使用 HMAC-SHA256，不透出 UserID |
| 数据库是否真正加密 | **否**。仍为普通 SQLite，SQLCipher 未实现；不能声称已加密 |
| 资源文件是否加密 | 原语已实现并通过篡改/错密钥测试，但**未接入下载与媒体管线**，当前落盘资源仍为明文 |
| Web 密钥保护 | 不可导出 CryptoKey 存于 IndexedDB，等同同源隔离；不具备硬件级保护，清除站点数据即丢密钥 |
| 日志敏感信息 | 登录日志已移除 token 并掩码 UserID；SDK 其他位置仍有多处 `userID` 日志字段（历史行为，未全量清理） |
| 账号删除/恢复 | 删除需显式调用 `RemoveAccountData`（先删目录、后删映射）；无密钥备份机制，卸载/清站点后数据不可恢复 |

## 6. 遗留问题

1. **SQLCipher**：需在具备 CGO 的环境验证 `go-sqlite3` + SQLCipher，或改用 `modernc.org/sqlite` 的加密方案；在此之前数据库保持明文，报告已标注。
2. **资源加密接入**：需把 `EncryptResourceFile` 接入 `internal/third/file` 下载落盘与媒体读取路径，并处理 `.part` 临时文件与原子改名。
3. **下载管理器/CacheManager**：未实现暂停、续传、重试、LRU、容量上限；当前只有目录契约。
4. **OPFS**：Web 资源文件未使用 OPFS，`navigator.storage.persist()` 未调用。
5. **平台密钥**：DPAPI / Keychain / Keystore / Secret Service 需由各平台绑定注入 `SetKeyProvider`；未注入时使用 0600 文件降级。
6. **真实平台验证**：macOS、iOS、Android、Linux 与真实浏览器（含多标签页、配额、清站点）需在对应环境补跑。
7. **旧库命名**：`LegacyDatabaseName` 与旧 Web 库名保留 UserID，属兼容代价，待数据迁移方案确定后可清理。
8. **C ABI / WASM 绑定**：接口未变，无需改调用方；Go 侧新增能力未导出到 C ABI。
