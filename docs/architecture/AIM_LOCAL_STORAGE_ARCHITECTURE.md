# AIM SDK 本地存储架构

## 目标

- 服务端 UserID 只用于身份认证，不进入任何目录名、文件名或存储空间名。
- 本地账号由稳定的 `LocalAccountID`（小写 UUIDv4）标识，首次创建后不再变化。
- 数据库、资源、缓存按账号隔离，路径统一由 `localstore` 提供。
- 原生平台使用文件系统 + SQLite，Web 使用 IndexedDB（OPFS 暂未启用），二者对上提供同一账号语义。

## 布局

原生（`dataDir` 为空时使用平台默认根，见下）：

```
aim/
├── accounts/
│   └── <localaccountid>/
│       ├── aim.db
│       ├── resources/{images,videos,audio,files,thumbnails,avatars}/
│       ├── cache/{previews,temporary}/
│       └── downloads/
└── system/
    ├── account_registry.db
    └── keys/account_registry.key, account_data.key
```

平台默认根：

| 平台 | 持久化根 | 说明 |
|------|----------|------|
| Windows | `%LOCALAPPDATA%/aim` | `os.Getenv("LOCALAPPDATA")`，缺失时回退 `aim` |
| macOS | `~/Library/Application Support/aim` | 缓存目录 `~/Library/Caches/aim` |
| Linux | `$XDG_DATA_HOME/aim` 或 `~/.local/share/aim` | 缓存 `$XDG_CACHE_HOME/aim` 或 `~/.cache/aim` |
| iOS/Android | 宿主传入的沙盒目录 | 需宿主使用 Application Support / filesDir，不得使用公共外部存储 |
| Web | 浏览器 origin | 无文件系统路径 |

当宿主通过 `dataDir` 传入目录时，若目录名已经是 `aim` 则直接作为根，否则在其下创建 `aim/`。

## 账号注册表

`localstore.Registry` 负责 `AIM UserID -> LocalAccountID`：

- 文件为 AES-256-GCM 加密的 JSON（AAD `aim.account-registry.v1`），不落明文 UserID。
- 写入通过临时文件 + `rename` 原子完成；跨进程用 `account_registry.db.lock` 互斥，进程内另有互斥锁。
- `ResolveAccount` 幂等：已存在映射直接复用，不存在则生成 UUIDv4 并写入。
- 注册表存在但无法解密时返回 `ErrRegistryCorrupt`，绝不静默新建账号空间。

## 密钥

`KeyProvider` 提供 32 字节密钥。默认实现把密钥写入 `system/keys/*.key`（0600），这是**降级方案**，不等于硬件安全：

| 平台 | 建议实现 |
|------|----------|
| Windows | DPAPI（`CryptProtectData`） |
| macOS/iOS | Keychain |
| Android | Keystore |
| Linux | Secret Service |

宿主通过 `localstore.SetKeyProvider` 注入。资源数据密钥 = `SHA-256("aim.resource.v1|" + 账号密钥 + LocalAccountID)`，每个账号独立。

## 数据库

- 每个账号独立 `aim.db`，文件名不含 UserID、手机号、版本号；Schema 版本仍由 `PRAGMA user_version` / GORM migration 管理。
- 改造前位于 `dataDir` 根目录的 `AIM_<ver>_<userID>.db`、`OpenIM_<ver>_<userID>.db` 会在首次登录时**移动**（含 `-wal`/`-shm`）到新账号目录，并在注册表记录 `LegacyDatabaseName`，不复制、不删除旧数据。
- 数据库内容加密（SQLCipher）**尚未启用**：本机 CGO 不可用，`go-sqlite3` 无法编译 SQLCipher 变体。当前数据库为普通 SQLite，报告已如实标注。

## 资源与缓存

- 持久化资源放 `resources/`，可清理数据放 `cache/`，用户主动下载放 `downloads/`。
- 资源文件加密已提供分块 AES-256-GCM 原语（`EncryptResourceFile` / `DecryptResourceFile`，64 KiB 分块、独立 nonce、认证失败返回 `ErrResourceAuth`），但**尚未接入下载/媒体管线**。
- 缓存清理与 LRU、下载断点续传、`.part` 原子改名尚未实现，见报告遗留项。

## Web

- `packages/web/wasm/aim-db-bridge.js`：
  - `aim_system`（IndexedDB）保存注册表与密钥；记录以 AES-GCM 加密，索引使用 HMAC-SHA256(UserID) 的十六进制值，不透出 UserID。
  - 数据密钥与 HMAC 索引密钥都是不可导出的 `CryptoKey`，持久化在 `keys` 对象仓库。
  - 账号数据库名为 `aim_account_<uuid>`；改造前 `AIM_v3_<userID>` 库若已存在则记录并继续使用（只读兼容，不丢数据）。
  - 多标签页并发通过 IndexedDB 事务与唯一索引兜底，冲突时回读已存在映射。
- 未实现 OPFS：当前浏览器文件资源仍由宿主/业务层处理；`navigator.storage.persist()` 未调用。
- Web 密钥保护上限是浏览器同源隔离，不具备硬件级保护；清除站点数据会丢失密钥与全部本地数据。

## 账号生命周期

| 操作 | 行为 |
|------|------|
| 登录 | 认证成功 → `ResolveAccount` → 复用或创建 ID → 初始化账号目录与数据库 |
| 退出 | 关闭数据库、释放运行时；保留数据库、资源与注册表映射 |
| 切换 | 关闭前一个上下文后加载新 ID，路径天然隔离 |
| 删除 | `Store.RemoveAccountData`：先删目录再删映射，必须由用户显式触发 |
| 卸载/清站点 | 原生数据随应用删除；Web 随站点数据删除，均不保证恢复 |

## 禁止事项

- 不得用 UserID、手机号、邮箱、昵称、`MD5(UserID)` 作为目录名或 LocalAccountID。
- 不得在业务模块中拼接存储路径。
- 不得把日志中的 UserID、Token、本地完整路径、消息正文写入普通日志。
