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
| 自有版本 | `AIM_VERSION` = `0.1.0`，tag `v0.1.0` |
| 对外 API / 协议 | 未修改，兼容既有客户端 |

## 3. 本次未改名（有意保留）

- Go module path `github.com/openimsdk/openim-sdk-core/v3`
- 包名 `open_im_sdk` / `open_im_sdk_callback`
- 绑定产物名 `open_im_sdk.aar`、`OpenIMCore.xcframework`
- 内嵌版本字符串（上游基线值），AIM 版本另由 `AIM_VERSION` 承载

改名会影响客户端工程引用与 gomobile 绑定，需单独评估，不在本次范围。

## 4. 演进原则

- 以 AIM 自身需求驱动，不再以 OpenIM 新版本为升级依据。
- 允许逐步重构模块边界、调整对外 API 增量能力、适配新平台。
- 破坏性 API 变更需版本号递增并提供迁移说明，并更新兼容矩阵。
