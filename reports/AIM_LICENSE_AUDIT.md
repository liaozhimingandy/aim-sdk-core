# AIM SDK 许可证审计（P7-E）

审计日期：2026-12-16
审计范围：`D:\temp\im\workspace\aim-core-sdk`（分支 `quality/code-audit`）
审计性质：**技术审计**。本文不构成法律意见，不对版权归属、AGPL 适用范围或商业授权作最终判断；需要决策的事项见 `reports/AIM_LICENSE_DECISION_REQUIRED.md`。

## 1. 结论摘要（事实层）

| 事实 | 证据 |
|------|------|
| 仓库根许可证是 **AGPL-3.0** | `LICENSE` 第 1–2 行：`GNU AFFERO GENERAL PUBLIC LICENSE Version 3` |
| 仓库声明代码部分源自 OpenIM SDK Core（AGPL-3.0） | `NOTICE`：`Baseline upstream: OpenIM SDK Core tag v3.8.3-patch.15, GNU AGPL-3.0`；`Portions ... remain subject to AGPL-3.0` |
| `packages/web` npm 包声明 **Apache-2.0**，但打包内含 Go Core WASM | `packages/web/package.json` `"license":"Apache-2.0"`；`npm pack --dry-run` 含 `wasm/aim.wasm`（38.4 MB） |
| `packages/react-native` 声明 Apache-2.0，原生模块链接 Go Core | `packages/react-native/package.json`；`AimSdkModule.kt` / `AimSdk.swift` |
| `bindings/nodejs` 声明 Apache-2.0，运行 Go Core | `bindings/nodejs/package.json` `"license":"Apache-2.0"` |
| `third_party/aim-protocol`、`third_party/aim-tools` 为 Apache-2.0 | 各自 `LICENSE` 第 1–2 行 |
| 仓库**没有**统一的第三方 NOTICE 清单 | 仅根 `NOTICE` 说明 OpenIM 来源，未列 npm/Go/LiveKit 依赖 |
| 未发现任何文件把 AGPL 改为 Apache 或删除历史版权头 | 本阶段只读审计；`git diff` 中无 LICENSE 变更 |

**风险判定（技术层）**：npm 包的 `license: Apache-2.0` 字段与包内实际分发的 AGPL 代码不一致，属于**许可证声明冲突**，在正式发布前必须解决；该字段本身不能对 WASM 或其他依赖代码重新授权。

## 2. 自有代码 / 历史代码边界

| 类别 | 路径 | 来源 | 当前许可证 | 是否可直接分发 |
|------|------|------|-----------|----------------|
| AIM 统一协议层 | `bindings/unified/` | P7-D 新增 | 根 AGPL-3.0（继承仓库） | 受 AGPL 约束 |
| C ABI 入口 | `capi/unified.go` | P7-D 新增 | 根 AGPL-3.0 | 受 AGPL 约束 |
| WASM 入口 | `wasm/p7d/main.go` | P7-D 新增 | 根 AGPL-3.0 | 受 AGPL 约束 |
| Web SDK | `packages/web/src/` | P7-D/E 新增 | 包声明 Apache-2.0 | **声明与仓库不一致** |
| RN SDK | `packages/react-native/` | P7-D 新增 | 包声明 Apache-2.0 | **声明与仓库不一致** |
| 平台源码 | `platforms/{ios,android,flutter}` | P7-D 新增 | 根 AGPL-3.0 | 受 AGPL 约束 |
| Go Core 主体 | `internal/`、`sdk/`、`client/`、`rtc/`、`event/`、`platform/` | OpenIM SDK Core 衍生 | AGPL-3.0 | 受 AGPL 约束，须履行 AGPL 义务 |
| 协议/工具副本 | `third_party/aim-protocol`、`third_party/aim-tools` | OpenIM 生态 | Apache-2.0 | 可按 Apache-2.0 分发，保留版权与 NOTICE |
| LiveKit SDK | npm / Swift / Android / Flutter / RN | LiveKit 官方 | Apache-2.0 | 可按 Apache-2.0 分发 |

**WASM 是否包含 AGPL 代码**：是。`packages/web/wasm/aim.wasm` 由本仓库 Go 源码（含 OpenIM 衍生代码）交叉编译产出，`scripts/build-wasm.mjs` 可复现；WASM 不是独立的新作品。

## 3. 依赖清单

### 3.1 Go 直接依赖（`go.mod`）

| 依赖 | 版本 | 许可证 | 引入路径 | 直接分发 | 修改过 | 主要义务 | 风险 |
|------|------|--------|----------|----------|--------|----------|------|
| github.com/aim-im/aim-protocol | v0.0.69-alpha.4（本地 replace） | Apache-2.0 | `third_party/aim-protocol` | 编译进二进制/WASM | 否 | 保留 LICENSE/NOTICE | 低 |
| github.com/aim-im/aim-tools | v0.0.0（本地 replace） | Apache-2.0 | `third_party/aim-tools` | 是 | 否 | 保留 LICENSE | 低 |
| github.com/coder/websocket | v1.8.13 | ISC | Go module | 编译进产物 | 否 | 保留版权声明 | 低 |
| github.com/golang/protobuf | v1.5.4 | BSD-3-Clause | Go module | 是 | 否 | 保留版权/免责声明 | 低 |
| github.com/google/go-cmp | v0.7.0 | BSD-3-Clause | Go module | 是 | 否 | 同上 | 低 |
| github.com/gorilla/websocket | v1.4.2 | BSD-2-Clause | Go module | 是 | 否 | 同上 | 低 |
| github.com/hashicorp/golang-lru/v2 | v2.0.7 | MPL-2.0 | Go module | 是 | 否 | 文件级 copyleft：修改过的 MPL 文件须公开 | 中 |
| github.com/jinzhu/copier | v0.4.0 | MIT | Go module | 是 | 否 | 保留声明 | 低 |
| github.com/patrickmn/go-cache | v2.1.0+incompatible | MIT | Go module | 是 | 否 | 保留声明 | 低 |
| github.com/pkg/errors | v0.9.1 | BSD-2-Clause | Go module | 是 | 否 | 保留声明 | 低 |
| golang.org/x/image | v0.49.0 | BSD-3-Clause | Go module | 是 | 否 | 保留声明 | 低 |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause | Go module | 是 | 否 | 保留声明 | 低 |
| gorm.io/gorm | v1.25.10 | MIT | Go module | 是 | 否 | 保留声明 | 低 |
| gorm.io/driver/sqlite | v1.5.5 | MIT | Go module | 是 | 否 | 保留声明 | 低 |

间接依赖（`go.mod` 第二段）：`mattn/go-sqlite3`（MIT）、`go.uber.org/{zap,atomic,multierr}`（MIT）、`jinzhu/{inflection,now}`（MIT）、`lestrrat-go/strftime`（MIT）、`golang.org/x/{mobile,mod,net,sys,text,tools}`（BSD-3-Clause）、`google.golang.org/{grpc,protobuf}`（Apache-2.0 / BSD-3-Clause）、`google.golang.org/genproto/googleapis/rpc`（Apache-2.0）。

### 3.2 npm / Web

| 依赖 | 版本 | 许可证 | 分发方式 | 备注 |
|------|------|--------|----------|------|
| livekit-client | 2.26.3 | Apache-2.0 | devDependency；E2E 页面从 `node_modules` 直接加载 | 正式包应改为 peerDependency 或由宿主打包 |
| playwright-core | 1.66.0 | Apache-2.0 | 仅开发/E2E | 不随包分发 |
| typescript | 5.9.3 | Apache-2.0 | 仅构建 | 不随包分发 |
| fake-indexeddb | 6.2.9 | Apache-2.0 | 仅单测 | 不随包分发 |

Web 包实际分发内容（`npm pack --dry-run`）：33 个文件，含 `dist/`、`wasm/aim.wasm`、`wasm_exec.js`、`aim-db-bridge.js`、`README.md`。**未包含** `LICENSE`/`NOTICE`（包根无独立许可证文件），这是发布阻断项之一。

### 3.3 平台 SDK / 依赖

| 平台 | 依赖 | 版本约束 | 许可证 | 分发形态 | 风险 |
|------|------|----------|--------|----------|------|
| Web | livekit-client | ^2.26.3 | Apache-2.0 | JS | 低 |
| iOS | LiveKit Swift SDK | Package.swift 约束 | Apache-2.0 | 静态/动态链接 | 低 |
| Android | LiveKit Android SDK | Gradle 约束 | Apache-2.0 | AAR 依赖 | 低 |
| Flutter | `ffi` ^2.1.2、`livekit_client` ^2.2.0 | pub | BSD-3-Clause / Apache-2.0 | Dart/原生插件 | 低 |
| RN | `@livekit/react-native` >=2.0.0、`livekit-client` >=2.0.0 | peer | Apache-2.0 | JS + 原生 | 低 |

Go Core 二进制/WASM 内还包含 OpenIM 衍生的 AGPL 代码，这一层与上述第三方依赖的宽松许可证**混合分发**。

## 4. 许可证边界分析（回答 P7-E 指定问题）

**Q1：AIM 自有代码有哪些？**
P7-D/E 新增的统一协议层、C ABI、WASM 入口、Web/RN/平台适配源码，以及本阶段新增的 E2E 脚本、诊断 API、CI 与文档。它们没有独立的许可证头，法律上随仓库根 AGPL-3.0。

**Q2：OpenIM 历史代码有哪些？**
`internal/`、`sdk/`、`client/`（含 `legacy_runtime.go`）、`rtc/`、`event/`、`platform/` 等沿用 OpenIM SDK Core v3.8.3-patch.15 的部分；`NOTICE` 已声明。

**Q3：哪些代码仍受 AGPL-3.0 约束？**
上表“受 AGPL 约束”的全部项，以及由这些源码编译出的 `libaim_sdk` / `aim.wasm` / AAR / XCFramework。

**Q4：WASM 是否包含 AGPL 代码？**
是。构建脚本与产物可复核；不存在“WASM 是独立 Apache 作品”的技术依据。

**Q5：是否存在不同许可证代码混合分发？**
是。三种混合同时存在：
1. AGPL Go Core + Apache-2.0 协议/工具副本；
2. AGPL WASM + Apache-2.0 npm 包装层；
3. AGPL 原生二进制 + Apache-2.0 LiveKit SDK。

**Q6：npm 包能否使用 Apache-2.0 声明？**
技术上不能据此重新授权包内 AGPL 代码。是否可对“纯 TypeScript 包装层”单独声明 Apache-2.0、而把 WASM 作为独立 AGPL 产物分发，属于**法律解释问题**，本审计不做结论。

**Q7：是否可以进行合法的双许可证授权？**
只有版权所有者（AIM 项目对自有代码、OpenIM 对衍生部分）有权决定。当前仓库未保存任何版权转让/再许可文件，无法从技术侧确认可以双许可。

**Q8：哪些第三方代码不能重新授权？**
OpenIM 衍生代码（AGPL）、MPL-2.0 的 `hashicorp/golang-lru/v2`（不能改为 MIT/Apache）、以及所有保留版权的第三方依赖。AIM 不能单方面更改其许可证。

**Q9：不同平台二进制分发需要履行哪些义务？**
- AGPL 部分：向接收者提供对应完整源码（含构建脚本）与许可证副本；网络服务场景下的 AGPL §13 源码提供义务需由部署方评估。
- Apache-2.0 部分：保留 LICENSE、NOTICE、版权与专利声明；修改文件需标注。
- MPL-2.0：MPL 覆盖文件若被修改，需公开该文件源码。
- npm 包：需随包携带许可证与 NOTICE；当前缺失。

## 5. 风险清单

| 编号 | 风险 | 级别 | 影响 | 建议动作（需决策） |
|------|------|------|------|--------------------|
| L1 | `packages/web` 声明 Apache-2.0，却分发 AGPL WASM | 高 | 误导下游、可能构成许可证违约 | 由权利人决定包许可证声明与 WASM 分发方式 |
| L2 | `packages/react-native`、`bindings/nodejs` 同样声明 Apache-2.0 并链接 Go Core | 高 | 同上 | 同上 |
| L3 | npm 包不含 LICENSE/NOTICE | 高 | Apache/AGPL 义务未履行 | 打包前加入许可证与 NOTICE |
| L4 | 仓库无第三方依赖 NOTICE 汇总 | 中 | Apache-2.0 依赖的 NOTICE 义务 | 生成 `THIRD_PARTY_NOTICES.md` |
| L5 | `hashicorp/golang-lru/v2` 为 MPL-2.0 | 中 | 修改该库文件会触发文件级开源义务 | 锁定不修改，或替换 |
| L6 | 商业闭源集成方与 AGPL 冲突 | 高 | 无法按闭源方式分发 | 商业授权谈判或改为合规开源分发 |
| L7 | LiveKit 各平台 SDK 版本未锁定到具体 commit | 低 | 可复现性 | 发布清单锁定版本 |

## 6. 未做与不可做

- 未修改根 `LICENSE`、`NOTICE`、任何第三方 `LICENSE`。
- 未把任何 AGPL 代码改为 Apache-2.0。
- 未删除 OpenIM 版权声明。
- 未对“AGPL 是否适用于纯 JS 包装层”“商业授权是否可行”给出法律结论。
- 未发布任何正式 npm/AAR/XCFramework 包。

## 7. 复核命令

```powershell
Get-Content LICENSE -TotalCount 3
Get-Content NOTICE
Get-ChildItem -Recurse -Filter LICENSE* -File | Where-Object {$_.FullName -notlike '*node_modules*'}
Get-ChildItem -Recurse -Filter package.json -File | Where-Object {$_.FullName -notlike '*node_modules*'} |
  ForEach-Object { $j=Get-Content $_.FullName -Raw | ConvertFrom-Json; "$($_.FullName) :: $($j.name) $($j.version) $($j.license)" }
go list -m all
cd packages/web; npm pack --dry-run
```
