# AIM 协议层品牌统一评估

日期：2026-12-12

## 结论摘要

协议层可以统一为 `aim`，但不能把这件事当成普通字符串替换。

- 真正对外暴露品牌的是 protobuf `package openim.*`，它决定 **gRPC 全路径**。当前有 **12 个服务、219 个 RPC（SDK 侧生成 217 个）**，改名后这些路径全部变化，旧客户端会直接收到 `Unimplemented`。
- 普通消息体本身不受 protobuf package 改名影响；仓库未使用 `google.protobuf.Any`，所以不存在 `type.googleapis.com/openim.*` 这类历史数据解码问题。
- 生成文件里的 `rawDesc` 是二进制描述符，**不能对 `.pb.go` 做文本替换**，必须用 `protoc` 重新生成，否则描述符长度和内容会损坏。
- 当前更紧急的问题不是品牌，而是 SDK 与 Server 的协议副本已经漂移：SDK 少了 Server 已有的 2 个 RPC。
- 建议顺序：**先收敛协议副本并补齐 RPC，再做 namespace 改名**。如果已经有旧客户端在线，必须做双命名空间兼容；如果全部客户端可同步升级，直接 lockstep 切换最简单。

## 1. 现状盘点

### 1.1 协议资产

| 项目 | 数量 |
| --- | --- |
| `.proto` 文件 | 18 |
| protobuf package | 15 个 `openim.*` + 3 个 `openmeeting.*` |
| gRPC 服务 | 12 |
| Server RPC 总数 | 219 |
| SDK 生成 RPC 总数 | 217 |
| 生成 `.pb.go` | 30 |
| 生成 `_grpc.pb.go` | 12 |
| 含 `openim.*` 的 `.pb.go` | 25 |
| 含 `openmeeting.*` 的 `.pb.go` | 5 |
| SDK 动态库中的 `openim` 字符串 | 672 |

按服务分布：

| 服务 | RPC |
| --- | --- |
| group | 39 |
| msg | 33 |
| user | 30 |
| friend | 27 |
| conversation | 26 |
| MeetingService | 17 |
| third | 14 |
| user（openmeeting） | 9 |
| RtcService | 9 |
| Auth | 7 |
| msgGateway | 6 |
| PushMsgService | 2 |

`openmeeting` 是独立品牌，若 AIM 要完全统一，也需要评估是否改为 `aim.meeting`；它涉及 3 个 proto、26 个 RPC。

### 1.2 两端协议副本已经漂移

SDK 和 Server 各自维护一份 `third_party/aim-protocol`，不是同一个模块实例。

- 18 个 proto 全部存在差异，最直接的原因是 Server 仍写 `go_package = "github.com/openimsdk/protocol/..."`，SDK 已改成 `github.com/aim-im/aim-protocol`。
- 把 `go_package` 归一化后，仍有 **16 个 proto 存在真实差异**。
- SDK 缺少 Server 已有的 2 个 RPC：
  - `/openim.auth.Auth/getExistingToken`
  - `/openim.conversation.conversation/DeleteConversations`
- 这说明当前不是“同一协议的两个消费者”，而是两份已经分叉的协议副本。

这个问题应该在品牌改名之前解决，否则改名会把两份分叉同时放大。

## 2. 改名影响分层

| 层级 | 示例 | 是否影响线协议 | 处理方式 |
| --- | --- | --- | --- |
| Go module / import path | `github.com/aim-im/aim-protocol` | 否 | 已基本完成，继续统一即可 |
| Go package 标识 | `package auth`、`package msg` | 否 | 编译期改名，更新 import 即可 |
| proto `package` | `package openim.auth` | **是** | 改 gRPC 全路径，必须双端同步 |
| gRPC service/method | `/openim.auth.Auth/getUserToken` | **是** | 改名后旧客户端不可用 |
| proto message 名 | `openim.sdkws.MsgStruct` | 低 | 普通二进制线格式不变；JSON/反射类型名会变 |
| `rawDesc` | `.pb.go` 内嵌描述符 | 间接 | 必须重新生成，禁止 sed |
| 注释、日志、文件名、文档 | `OpenIM` | 否 | 可直接统一 |

关键点：

1. **protobuf 二进制 wire format 不包含 package 名**，所以普通消息字段编码不会因为 `openim` 改 `aim` 而变化。
2. **gRPC 方法路径包含 package 名**，所以 RPC 调用会断。这是本次改名的主要成本。
3. 仓库没有使用 `Any` / `TypeUrl`，因此不存在“历史消息里存了 `type.googleapis.com/openim...` 导致旧数据解不开”的问题；但如果有外部系统按 protobuf 全名做反射或 JSON 类型映射，仍需同步。
4. `rawDesc` 是 protobuf 描述符的字节串。直接文本替换会改变字节长度和字段顺序，运行时会报 descriptor 解析错误。正确做法是改 `.proto` 后用固定版本的 `protoc` 重新生成。

## 3. 三种可选路径

### 方案 A：只做安全层改名，保留 `openim.*` 线协议

内容：

- 统一 Go module、目录、注释、日志、文档、构建产物名、数据库名。
- protobuf `package` 保持 `openim.*`，gRPC 路径不变。
- 二进制里仍会保留 `openim` 描述符字符串，无法做到“构建产物零 openim”。

优点：零兼容风险，可立即做。
缺点：品牌不彻底，`strings` 仍能看到 `openim`。
适用：近期不能停服、不能要求所有客户端升级。

### 方案 B：Lockstep 全量改名（推荐用于当前闭源预发布阶段）

内容：

- 把 `package openim.*` 改为 `package aim.*`，`openmeeting.*` 视决策改为 `aim.meeting.*`。
- 重新生成全部 `.pb.go` / `_grpc.pb.go`。
- Server 与所有客户端同一版本发布，旧客户端不再兼容。
- 协议版本号提升，服务端拒绝旧版本客户端并返回明确升级提示。

优点：一次改干净，代码和产物品牌统一，长期维护成本最低。
缺点：必须整包升级；已有安装的移动端/桌面端会断连，需要强制升级策略。
适用：当前没有外部客户，或所有客户端可统一发版。

### 方案 C：双命名空间兼容

内容：

- 保留 `openim.*` 旧服务和旧消息。
- 新增 `aim.*` 新服务，Server 同时注册新旧两套 service，复用同一业务实现。
- 新客户端走 `aim.*`；旧客户端继续走 `openim.*`。
- 观察一个版本周期后删除旧命名空间。

优点：可灰度、可回滚，旧客户端不受影响。
缺点：12 个服务、219 个 RPC 要维护两套注册和消息类型；代码量、测试矩阵、二进制体积都会增加。
适用：已有大量不可控旧客户端，且不能强制升级。

## 4. 推荐实施顺序

### P0：先收敛协议，不要先改名

1. 选定一份 canonical `aim-protocol`，以 Server 版本为基线，因为 Server 多 2 个 RPC。
2. 把 SDK 缺失的 `getExistingToken`、`DeleteConversations` 补齐。
3. 统一 `go_package` 为 `github.com/aim-im/aim-protocol`，修正 Server 的 `gen.cmd` 里残留的 `openimsdk`。
4. 两端用同一份 proto 和同一组 `protoc` / `protoc-gen-go` / `protoc-gen-go-grpc` 版本重新生成。
5. 先跑通当前 `openim.*` 路径下的 SDK ↔ Server 联调，确认没有功能回退。

### P1：决定兼容策略

- 没有旧客户端：走方案 B，lockstep。
- 有旧客户端且不能强制升级：走方案 C，双命名空间。
- 短期只要求产物不再出现品牌：走方案 A，但要接受描述符残留。

### P2：执行 namespace 改名

1. 修改 18 个 proto 的 `package`；`openmeeting` 单独决策。
2. 重新生成，不手工改 `.pb.go`。
3. 更新 Server 的 service 注册、客户端、网关、测试和部署配置。
4. 如果走方案 C，增加旧 service 注册和消息转换层。
5. 提升协议版本，增加握手/版本校验。

### P3：验收

- `strings libaim_sdk.so | grep -ci openim` 达到约定目标（方案 B 应为 0；方案 A 允许描述符残留）。
- `go test ./...`、Server 单测、SDK 单测全部通过。
- 新旧客户端矩阵：新客户端 ↔ 新 Server、旧客户端 ↔ 新 Server（仅方案 C）。
- 登录、会话、消息收发、群、好友、已读、推送全部跑通。
- 检查日志、错误信息、数据库、构建产物中没有新增旧品牌。

## 5. 工作量与风险

| 工作 | 预估 | 风险 |
| --- | --- | --- |
| 协议副本收敛 + 补 2 个 RPC | 0.5～1 天 | 低 |
| Lockstep 改名 + 全量回归 | 1～2 天 | 中，主要是旧客户端断连 |
| 双命名空间兼容 | 3～5 天 | 高，双套 service 和消息类型维护 |
| `openmeeting` 一并改名 | 额外 0.5～1 天 | 中，独立服务边界要确认 |

最大的风险不是改代码，而是发布策略：只要还有旧客户端连新 Server，namespace 改名就是破坏性变更。

## 6. 最终建议

当前 AIM 仍是 `v0.1.0` 预发布阶段，建议：

1. **先做 P0 协议收敛**，把 SDK 缺失的 2 个 RPC 补齐，消除两份协议漂移。
2. 如果没有已分发且无法升级的客户端，**直接走方案 B**，把 `openim.*` 一次改成 `aim.*`，同步发 Server 和全部客户端。
3. 如果已经有存量客户端，**走方案 C**，保留一个版本的 `openim.*` 兼容层，再下线。
4. 不建议只改 `.pb.go` 字符串；必须改 proto 后重新生成。

这样能在控制兼容风险的前提下，把协议层品牌真正统一，而不是只把表面日志改掉。
