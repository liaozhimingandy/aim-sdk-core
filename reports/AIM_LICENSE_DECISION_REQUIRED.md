# AIM SDK 许可证待决策事项（P7-E）

日期：2026-12-16
状态：**未决（OPEN）** —— 在下列决策完成前，AIM SDK 不得发布正式商业包。

本文件只列事实、可选路径与决策问题，不替用户或法务做判断。技术审计见 `reports/AIM_LICENSE_AUDIT.md`。

## D1. 仓库根许可证与 npm 包声明冲突

**事实**
- 根 `LICENSE` = AGPL-3.0；`NOTICE` 声明代码部分源自 OpenIM SDK Core（AGPL-3.0）。
- `packages/web/package.json`、`packages/react-native/package.json`、`bindings/nodejs/package.json` 均声明 `Apache-2.0`。
- `packages/web` 实际分发 `wasm/aim.wasm`（38.4 MB），该 WASM 由本仓库 Go 源码编译，包含 OpenIM 衍生代码。

**需要决策的问题**
1. 这三个包最终对外声明的许可证是什么？
2. WASM 是否继续随 npm 包分发？若继续，包整体是否改为 AGPL-3.0？
3. 若坚持 Apache-2.0 包装层，是否有权利人书面依据支持“包装层与 WASM 分离授权”？

**可选路径（需法务确认后才可执行）**
- A：全部改为 AGPL-3.0，按 AGPL 履行源码提供义务。
- B：包装层 Apache-2.0 + WASM 独立 AGPL 产物（两个制品、两套许可证）。
- C：取得 OpenIM 商业授权/再许可后，按商业许可证分发。
- D：移除 AGPL 衍生部分，改为独立实现（工作量与风险最大）。

**决策人**：项目负责人 + 法务顾问。
**当前动作**：未修改任何许可证字段；未发布。

## D2. 商业分发与闭源集成

**事实**
- AGPL-3.0 对通过网络提供的修改版本有源码提供义务（§13），对分发二进制有对应源码义务。
- 目前没有版权转让、商业授权或双许可文件。

**需要决策的问题**
1. 目标客户是否要求闭源集成/私有部署？若是，是否采购 OpenIM 商业授权？
2. 是否接受 AGPL 开源分发模式？
3. 是否需要双许可证（AGPL + 商业）？谁有权授予商业许可？

**当前动作**：不发布正式商业 SDK；不对外承诺许可证。

## D3. 发布产物必须补齐的法律材料

**事实**
- `npm pack --dry-run` 显示 Web 包 33 个文件，**不含** LICENSE/NOTICE。
- 仓库没有第三方依赖 NOTICE 汇总。
- AAR/XCFramework 尚未构建，发布清单未建立。

**需要决策的问题**
1. 每个平台产物随附哪些文件（LICENSE、NOTICE、THIRD_PARTY_NOTICES、源码获取地址）？
2. AGPL 源码提供方式：随包附带、独立源码包，还是可公开访问的固定 URL？
3. 发布审批人是谁？

**当前动作**：`docs/platform/AIM_SDK_RELEASE_GUIDE.md` 已列出必需材料清单，但未生成最终法律文件。

## D4. 第三方许可证义务确认

**事实**
- Go 直接依赖中 `hashicorp/golang-lru/v2` 为 MPL-2.0；其余为 MIT/BSD/Apache/ISC。
- LiveKit 各平台 SDK 为 Apache-2.0。
- `third_party/aim-protocol`、`third_party/aim-tools` 为 Apache-2.0。

**需要决策的问题**
1. 是否接受 MPL-2.0 的文件级义务（不修改即只保留许可证）？
2. 是否由法务确认 Apache-2.0 NOTICE 的汇总格式？
3. 是否存在未识别的专利或商标风险（如 LiveKit、OpenIM 名称使用）？

**当前动作**：仅完成依赖清点，未生成 NOTICE 汇总。

## 阻塞结论

- 许可证审计：**已完成技术审计**。
- 许可证冲突：**未解决**，需要上述决策。
- 正式发布：**BLOCKED**，直到 D1–D4 有明确书面结论。

## 建议的决策顺序

1. 法务确认 D1（包许可证与 WASM 分发方式）。
2. 商务确认 D2（商业授权模式）。
3. 按结论生成 NOTICE/许可证随包材料（D3）。
4. 完成 D4 第三方义务核对后，才进入发布审批。
