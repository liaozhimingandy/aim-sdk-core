# AIM Core SDK 架构

本文描述 `aim-core-sdk` 基线（`d6e0b549`）的实际代码结构。

## 1. 分层

```
open_im_sdk/            对外 API：登录、消息、会话、好友、群、用户、第三方
open_im_sdk_callback/  回调接口（连接、消息、会话、好友…）
sdk_struct/             对外数据结构（消息、会话、群成员…）
internal/               业务实现层
  ├── login/            登录、Token、重连
  ├── conversation_msg/ 消息收发、会话、同步（Seq 增量）
  ├── relation/         好友关系
  ├── group/            群组
  ├── user/             用户资料
  ├── third/            对象存储（图片/文件）
  ├── notification/     通知
  └── ...
pkg/                    基础设施
  ├── db/               本地 SQLite 存储（消息、会话、好友…）
  ├── network/          WS/HTTP 客户端封装
  ├── s3/               对象存储上传下载
  ├── callback/         回调分发
  └── common/           工具与常量
wasm/                   WebAssembly 入口与 JS 封装
```

## 2. 连接与请求

- 长连接：`pkg/network` 中的 WebSocket 客户端，负责建连、心跳、鉴权、请求/响应匹配、断线重连。
- HTTP：API 调用（登录、资料、对象存储凭证等）走 `pkg/network` 的 HTTP 客户端，请求头需带 `operationID`。
- 请求模型：请求体 + `reqIdentifier` + `operationID`，响应按 `operationID` 回调。

## 3. 消息与同步

- **发送**：组装 `MsgStruct`（含 `clientMsgID`）→ 通过 WS 发送 → 服务端返回 `serverMsgID` 与 `Seq` → 本地落库并更新会话。
- **接收**：WS 下行消息 → 去重（按 `clientMsgID`/`serverMsgID`）→ 落库 → 回调上层。
- **同步**：按会话维护本地最大 Seq，登录/重连后拉取增量；服务端 Seq 空洞允许存在，客户端按序补齐。
- **本地存储**：SQLite 表按会话/消息分表，消息写入带占位与状态（发送中/成功/失败）。

## 4. 媒体

- 图片/文件：先向服务端 `third-rpc` 申请上传凭证/预签名地址，SDK 直传对象存储，成功后把 URL 与元信息写入消息 content。
- 下载：按 URL 直接下载；`publicRead=false` 时使用服务端返回的预签名地址。

## 5. 平台绑定

- `open_im_sdk/` 与 `open_im_sdk_callback/` 为 gomobile 绑定目标（AAR/XCFramework）。
- `wasm/cmd/main.go` 为 WASM 构建入口（`GOOS=js GOARCH=wasm`）。
- 平台验证状态见 `PLATFORM_SUPPORT.md`，未实测平台一律标注 NOT_TESTED。

## 6. 未实现 / 不在本基线

- 无 AIM 自研的额外协议或消息格式变更。
- 服务端 DLQ/恢复扫描等能力变化不影响 SDK 侧代码，但会改变可见的重复/乱序表现，需联合测试确认。
