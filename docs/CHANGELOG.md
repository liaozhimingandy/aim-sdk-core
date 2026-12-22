# AIM SDK Core 变更日志

本文件只记录 AIM 自身的版本变更。OpenIM SDK Core 仅作为初始代码来源，相关历史记录不再作为本仓库的变更日志维护（来源说明见 `NOTICE` 与 `docs/UPSTREAM_PROVENANCE.md`）。

## 版本约定

- 模块路径：`aim/aim-sdk-core`
- 协议版本：`aim.v1`（41 方法 / 22 错误码 / 全量事件清单见 `bindings/unified/protocol.go`）
- 版本号格式：`<主>.<次>.<修订>[-阶段]`，当前 `27.0.0-beta`
- 版本唯一定义：`version/version.go` 的 `Base` 常量；`version/version` 文件与其保持同值，测试强制校验

## 27.0.0-beta（2026-12-22）

- 封版升级：SDK Core、WASM、Android AAR、iOS/Flutter/RN/Node 元数据统一升级到 `27.0.0-beta`。
- 包含 QR / Invite 邀请能力与协议实现（个人二维码、群二维码、扫码识别、邀请链接解析）。
- 保留已发布 `v26.12.1-beta-candidate` 与 `v26.12.0-beta` 历史标签。

## 26.12.1-beta（2026-12-17）

- 全量事件监听审计：补齐连接断开/重连、初始化/登录失败、消息发送开始、自定义业务通知、RTC 单呼/群呼/群媒体等真实事件。
- 统一事件信封：增加 `eventId`、`accountId`、`conversationId`、`clientMsgID`、`serverMsgID`、`correlationId`、`error` 字段并保持 payload 原始 JSON 形态。
- Android JNI/Kotlin：事件队列分层缓冲（进度/输入态/媒体状态可淘汰，关键事件保留），SharedFlow 改为挂起背压避免静默丢弃；RTC 监听器补齐全部真实事件；新增生命周期与业务监听器。
- 保留已发布 `v26.12.0-beta` Tag 与产物；本次为新版本独立迭代。

## 26.12.0-beta（2026-12-16）

- 版本号统一为 `26.12.0-beta`，与 Server 共用同一版本口径；`GetSdkVersion` / WASM / 原生绑定统一返回 `v26.12.0-beta`。
- 版本改为全局常量 `version.Base`，构建不再依赖散落在文档或脚本里的版本字符串。

## 0.1.0-p7e.1（2026-12-16）

- 新增 Web 双浏览器真实 LiveKit 音视频 E2E（`packages/web/scripts/rtc-e2e.mjs`），分层校验 Token / Signaling / ICE / Publish / Subscribe / RTP / Playback。
- 修复被叫方在通话已被服务端结束时收不到 `rtc.call.ended`（`client/rtc.go` 对账条件）。
- Web 媒体适配层新增 `stats()` 媒体诊断、远端音频/视频挂载、`attachAudio`/`attachVideo` 选项。
- React Native 包修复类型导出、`switchCamera` 调用与事件回调签名，`tsc --noEmit` 通过。
- 平台能力矩阵改为 SOURCE_COMPLETE / BUILD_PASS / UNIT_TEST_PASS / E2E_PASS / DEVICE_PASS / BLOCKED 口径。

## 0.1.0-p7d.1

- 统一协议层（`bindings/unified`）、C ABI（`capi`）、WASM 入口（`wasm/p7d`），41 方法 / 22 错误码 / 31 事件。
- 新增 Web WASM + TypeScript SDK、iOS Swift、Android Kotlin、Flutter Dart、React Native 平台适配源码。
- 新增协议生成器 `tools/genprotocol` 与跨平台一致性检查 `tools/consistency`。

## 0.1.0

- AIM SDK Core 独立基线：统一 Client（IM + RTC）、共享基础设施、Seq/离线同步、媒体与会话状态收敛。
