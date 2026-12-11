# AIM Core SDK 迁移清单（SDK_MIGRATION_MANIFEST）

- 执行时间：2026-12-11
- 源仓库：`D:\temp\im\workspace\openim-sdk-core`（tag `v3.8.3-patch.15`，commit `d6e0b549`，detached HEAD，工作区干净）
- 目标仓库：`D:\temp\im\workspace\aim-core-sdk`（独立 Git 仓库，main = `5f8f206f`，tag `v0.1.0`）
- 迁移方式：`git clone --no-hardlinks` 克隆源仓库 → 移除 `origin` → 删除上游 remote-tracking 引用 → 以 `d6e0b549` 建立 AIM `main`

## 1. 迁移判定原则

| 类别 | 处理方式 | 结果 |
|---|---|---|
| 核心源码（`open_im_sdk*`、`internal/`、`pkg/`、`sdk_struct/`） | 必须迁移 | 已迁移，内容未改动 |
| 单元测试与集成测试（`test/`、`integration_test/`、各包 `*_test.go`） | 必须迁移 | 已迁移，内容未改动 |
| 测试工具（`msgtest/`、`tools/`、`scripts/`） | 检查后迁移 | 已迁移，内容未改动 |
| 协议定义与生成代码（`open_im_sdk` 接口层、`sdk_struct`） | 必须迁移 | 已迁移 |
| 配置与构建模板（`Makefile`、`.goreleaser.yaml`、`.github/`、`wasm/`） | 必须迁移 | 已迁移 |
| 许可证与来源（`LICENSE`、`NOTICE`、`README.md`、`README_zh-CN.md`） | 必须保留 | 已保留，另加 `docs/upstream/` 副本 |
| 文档 | 检查后迁移 | 原 `README*.md` 保留；新增 AIM `docs/` |
| 日志、编译产物、运行时缓存 | 不迁移 | 未纳入 |

## 2. 文件级迁移对照

迁移共 319 个受控文件，目录维度与源仓库保持一致，逐目录对照如下：

| 源路径 | 目标路径 | 是否迁移 | 内容调整 | 说明 |
|---|---|---|---|---|
| `open_im_sdk/`、`open_im_sdk_callback/` | 同名 | 是 | 无 | SDK 公共 API 与回调 |
| `internal/` | 同名 | 是 | 无 | 连接、消息、会话、好友、群、第三方等实现 |
| `pkg/` | 同名 | 是 | 无 | 网络、db、ccontext、version 等基础包 |
| `sdk_struct/` | 同名 | 是 | 无 | 对外数据结构 |
| `integration_test/` | 同名 | 是 | 无 | 集成测试与工具 |
| `msgtest/` | 同名 | 是 | 无 | 多端/发送模拟测试工具 |
| `test/` | 同名 | 是 | 无 | 端到端测试入口 |
| `wasm/` | 同名 | 是 | 无 | WASM 适配代码 |
| `tools/`、`scripts/` | 同名 | 是 | 无 | 构建/生成脚本 |
| `Makefile`、`.goreleaser.yaml`、`.github/` | 同名 | 是 | 无 | 构建与 CI 模板（未建立上游同步工作流） |
| `go.mod`、`go.sum` | 同名 | 是 | 无 | 模块路径保持 `github.com/openimsdk/openim-sdk-core/v3` |
| `LICENSE` | 同名 | 是 | 无 | AGPL-3.0 原文保留 |
| `NOTICE` | 同名 | 是（新增） | — | 声明衍生自 OpenIM SDK Core，不改变许可证 |
| `README.md`、`README_zh-CN.md` | 同名 | 保留 | 品牌说明统一到 AIM README，原 README 副本置于 `docs/upstream/` | 保留来源可追溯 |
| `AIM_VERSION` | 新增 | — | — | 内容 `0.1.0`；因 Windows 大小写不敏感且根目录已有 `version/` 目录，无法命名 `VERSION` |
| `docs/` | 新增 | — | — | AIM 自有架构、构建、平台、协议、测试、独立性、许可证、来源文档 |
| `reports/` | 新增 | — | — | 迁移与基线测试报告目录 |
| `identifier.sqlite` | 同名 | 是 | 无 | 基线自带的本地 sqlite 标识库 |
| `.DS_Store` | 同名 | 是 | 无 | 基线遗留文件，未删除（避免改动源内容判定） |
| `test/open-im-sdk-core.2026-12-11`（未跟踪） | 未迁移 | 否 | — | 本轮测试运行产生的临时构建产物，非有效代码 |

## 3. 未提交内容核对

- 源仓库克隆前 `git status` 干净，无未提交修改、无未跟踪有效代码。
- 源仓库 detached HEAD 于 tag `v3.8.3-patch.15`，无本地分支领先/落后情况需要合并。
- 未发现其他分支存在需要迁移的 AIM 改造成果。

## 4. 遗留与不确定项

1. `identifier.sqlite`、`.DS_Store` 属基线内容，保留原样；是否在后续版本清理需单独立项。
2. Windows 宿主大小写不敏感导致根 `version/` 目录与 `VERSION` 文件名冲突，版本文件改用 `AIM_VERSION`。
3. 模块路径、包名仍为 `github.com/openimsdk/openim-sdk-core/v3`，本轮不做改名（避免影响 import 与构建）。
4. 源仓库本身未改动、未删除、未推送。

## 5. 结论

SDK 侧有效代码完整迁移，无确认遗漏；许可证与来源信息保留；AIM 独立仓库基线建立。
