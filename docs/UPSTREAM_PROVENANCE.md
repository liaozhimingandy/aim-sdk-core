# 上游来源与追溯（aim-core-sdk）

## 1. 来源

| 项 | 值 |
| --- | --- |
| 原始项目 | OpenIM SDK Core（github.com/openimsdk/openim-sdk-core） |
| 原始许可证 | AGPL-3.0 |
| 迁移源目录 | `D:\temp\im\workspace\openim-sdk-core` |
| 上游基线 Commit | `d6e0b549db904d0327d76ef7c9c283203879a095`（tag `v3.8.3-patch.15`） |
| 迁移时源仓库状态 | detached HEAD 于该 tag，工作区干净，无未提交修改 |

## 2. 纳入内容

- 该基线下的全部源码、测试、构建脚本、WASM 入口、gomobile 绑定入口。
- 原仓库除 `main` 外的 40 余个上游分支引用（`test-*`、`release-*`、`changelog-*` 等）为上游开发痕迹，未引入本仓库，也未保留为本地分支。
- 原始 `README.md`、`README_zh-CN.md` 副本保留在 `docs/upstream/`，用于说明来源。
- 原始 `LICENSE` 原样保留。

## 3. 迁移决策

| 项 | 决策 | 原因 |
| --- | --- | --- |
| 历史提交 | 保留（本地 clone 继承 `.git` 历史） | 便于追溯来源；不构成上游跟踪 |
| 上游分支 | 删除 | AIM 不存在对应开发分支，保留会造成同步错觉 |
| 远程 | 删除 `origin` 及全部 `refs/remotes/*` | 独立性核心要求 |
| 代码修改 | 无（除文档/README/版本文件） | 保持 SDK 基线，避免协议风险 |

## 4. 追溯方式

```powershell
git log --oneline -10
git tag                      # 上游历史 tag 保留，用于对照
git remote -v                # 应为空
git branch -a                # 仅 main
```
