# 项目独立性说明（aim-core-sdk）

## 1. 定位

`aim-core-sdk` 是 AIM 即时通讯系统的客户端核心库仓库，独立维护、独立发布、独立演进。代码初始技术基础来自 OpenIM SDK Core（AGPL-3.0），此后仅作为历史来源。

## 2. 独立性事实

| 项 | 状态 |
| --- | --- |
| 独立 Git 仓库（自有 `.git`） | 是，`D:\temp\im\workspace\aim-core-sdk` |
| 远程配置 | 无（`git remote -v` 为空） |
| 上游分支跟踪 | 无（无 `remotes/origin/*`、无 upstream 配置；上游 40+ 分支引用已删除） |
| 上游同步脚本 / CI | 无 |
| 主分支 | `main`，基线 `d6e0b549` |
| 自有版本 | `AIM_VERSION` = `26.12.1-beta`，tag `v26.12.1-beta` |
| 对外 API / 协议 | API 形态不变，包名已改；协议描述符保留上游命名空间 |

## 3. 品牌命名

- Go module path `aim/aim-sdk-core`
- 包名 `aim_sdk` / `aim_sdk_callback`
- 绑定产物名 `aim_sdk.aar`、`AIMCore.xcframework`、`aim.wasm`
- 本地 SQLite 文件名 `AIM_<版本>_<用户ID>.db`，旧 `OpenIM_*.db` 自动迁移
- 日志前缀 `aim-sdk-core.<日期>`
- 内嵌版本字符串 `v26.12.1-beta`，与 `AIM_VERSION` 一致

仍保留的上游痕迹仅用于来源追溯或协议兼容：源码版权头、`NOTICE`、`docs/upstream/`、protobuf 描述符中的 `openim.*` 命名空间。后者属于协议级命名，改动需与 `aim-server` 同步生成与联调，不在本次外观改名范围。

## 4. 演进原则

- 以 AIM 自身需求驱动，不再以 OpenIM 新版本为升级依据。
- 允许逐步重构模块边界、调整对外 API 增量能力、适配新平台。
- 破坏性 API 变更需版本号递增并提供迁移说明，并更新兼容矩阵。

