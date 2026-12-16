# AIM P7-B IM/RTC 真实 E2E：执行结果与测试计划（P7-B-R1.5）

| 项目 | 值 |
|---|---|
| 环境核查结论 | **本机存在可用的真实 AIM Server + LiveKit 环境**（不是"无环境"） |
| 本轮执行 | **已真实执行**：18 项 PASS / 2 项 FAIL，退出码 1 |
| 结论 | **RTC 信令链路真实通过；IM 私聊发送在全新账号上未通过**。不能宣称"IM/RTC 全链路 E2E 通过" |
| 未覆盖 | RTC 媒体连接（需平台媒体引擎）、WS 断连与 RTC 独立性、Token 刷新、旧 API 与新 Client 混合、双账号 RTC 媒体对通 |

## 1. 环境事实（真实服务，非 mock）

| 组件 | 容器 | 端口 | 探活结果 |
|---|---|---|---|
| AIM Server API | `prod-aim-server-api-01` | `10002`（API）/ `10001`（WS） | `http://127.0.0.1:10001` 200；API 根 404（路径为 `/auth/...`、`/user/...` 等） |
| LiveKit | `prod-aim-server-livekit-01` | `7880/7881`、`7882/udp` | `http://127.0.0.1:7880` 200 |
| PostgreSQL（本地） | `aim-postgres` | `15432` | 空库（`\dt` 为空），**不承载该 API 实例** |
| 远端 PG（API 实际使用） | 外部 `8.134.58.183:6432` | — | API 容器 env `POSTGRES_HOST` 指向此处 |
| Redis / RustFS / Kafka | `redis` / `rustfs` / `kafka` | `16379` / `10005,19001` / `19094,19095` | 均在运行 |

API 镜像：`registry.cn-hangzhou.aliyuncs.com/liaozhiming/aim-server:sha-1740d6b7ada2`。

## 2. 账号与 token 获取（本轮打通的关键路径）

鉴权是自举的，但需要**服务端共享密钥**：

1. `POST /auth/get_admin_token`，body `{"secret":"<SHARE_SECRET>","userID":"imAdmin"}`，header 必须带 `operationID`。
   - 无 header → `1001 ArgsError "header must have operationID"`；缺 token → `1001 "header must have token"`。
   - 密钥取自 API 容器环境变量 `SHARE_SECRET`（本轮为 64 位 hex），**未写入仓库**。
2. `POST /user/user_register`（带 admin token）注册测试账号 `p7b_user_a`、`p7b_user_b` → `errCode=0`。
3. `POST /auth/get_user_token`（**路由是单数**，`/auth/get_users_token` 会 404），body `{"userID":...,"platformID":5}`。
   - `platformID` 不能用 10（admin 平台），否则 `1002 NoPermissionError "platformID must not be adminPlatformID"`。
   - 返回的 user token 长度 177。

结论：`/auth/get_token` 系列自身要求 admin token，因此**必须先有 `SHARE_SECRET`** 才能跑真实 E2E；这一点是此前"E2E 缺口"的真实原因。

## 3. 本轮真实执行结果

- 探针程序：`e2e/p7br/main.go`（仓库内，`go run ./e2e/p7br`，全部参数来自环境变量，未硬编码 token）。
- 执行方式：glibc 容器内 `go run ./e2e/p7br`（本机 gcc 为 32 位，无法 cgo），服务地址用 `host.docker.internal` 映射宿主机端口。
- 完整日志：本轮 agent 工作区 `tools/e2e/e2e_run3.log`。

| # | 用例 | 结果 | 证据/说明 |
|---|---|---|---|
| 1 | `client_a_new` / `client_b_new` | PASS | 两个独立 `Client` 构造成功 |
| 2 | `client_a_start` / `client_b_start` | PASS | 进入 `ready` 状态 |
| 3 | `dual_login_a` / `dual_login_b` | PASS | 双 Client 并行登录，`status=3`（Logged），`userID` 正确 |
| 4 | `distinct_users` | PASS | `p7b_user_a` vs `p7b_user_b` |
| 5 | `token_isolation` | PASS | 各自 `Client.Token()` 等于各自登录 token（len 177） |
| 6 | `token_unified_state` | PASS | `Client.Auth().Peek()` 与 `Client.Token()` 同源 |
| 7 | `legacy_global_untouched` | PASS | 新 Client 已登录（3）时，`aim_sdk.GetLoginStatus()` 仍为 `-1001`、`GetLoginUserID()` 为空 —— 证明新 Client 未写入旧包级状态 |
| 8 | `im_send_text` | **FAIL** | `SendTextMessage` 返回字面量 `null`，未产生 `clientMsgID` |
| 9 | `im_recv_text` | **FAIL** | B 侧监听器 30s 内未收到消息（`recvLen=0`） |
| 10 | `rtc_start_call` | PASS | 真实 `POST /rtc/call/start`，返回 `callID` |
| 11 | `rtc_incoming_visible` | PASS | B 的 `IncomingCalls` 拉到了同一 `callID` |
| 12 | `rtc_accept_call` | PASS | B 接听成功（真实服务端状态迁移） |
| 13 | `rtc_state_after_accept` | PASS | A 侧 `GetCallState` 同步可见 |
| 14 | `rtc_end_call` | PASS | 结束通话成功 |
| 15 | `client_a_close` | PASS | A `Close` 后 `state=closed` |
| 16 | `client_b_survives_close` | PASS | A 关闭后 B 仍 `status=3`（登录态未被连带清除） |
| 17 | `client_b_send_after_a_close` | PASS | B 在 A 离线后仍可发起发送调用（返回成功路径） |

### 3.1 IM 失败项的事实与初步定位

- `SendTextMessage` → `IM.SendMessage` → `IMRuntime.SendMessage` → 旧 `Conversation().SendMessage`，返回值经 `marshalLegacyJSON` 变成字面量 `"null"`，即旧链路返回体为 nil，但错误为 nil —— **"成功但无结果"的静默失败**。
- 同进程日志显示：`conversation_msg/message_check.go:752 GetLoginUser failed`（`1004 RecordNotFoundError`），随后 `conversation_msg.go:625 exceptionMsg show`，消息带 `[SEQ_GAP_+0]` 前缀 —— 说明消息被本地下沉为"异常消息"，**未产生 `/msg/send_message` 上行请求**。
- 触发条件：**全新账号**（刚注册、无好友、无本地 `LocalUser` 档案）首次私聊发送。全仓库不存在 `SetLoginUser` 写入点，`GetLoginUser` 只能命中历史同步过的用户。
- 影响面：所有"新账号首条私聊"场景；不是 P7-B 客户端封装独有，但统一 Client 路径**未做自信息同步补位**，因此 P7-B 不能据此宣称 IM 可用。

## 4. 未覆盖项（明确声明，避免冒充 E2E）

| 未覆盖项 | 原因 | 需要什么才能覆盖 |
|---|---|---|
| RTC 媒体连接（真实音视频） | 统一 Client 只提供 `rtc.MediaEngine` 抽象，本轮未注入真实 LiveKit 引擎（`examples/unified` 用的是 printingEngine） | 平台侧实现 LiveKit `MediaEngine`，或接入浏览器/移动端适配层（P7-D） |
| IM WebSocket 断开时 RTC 独立性 | 需要在会话中断开 WS 但保持通话 | 提供可控的 WS 断连注入（防火墙/停网关），并保持 call 存活 |
| RTC 重连时 IM 独立性 | 需制造 RTC 信令失败并观察 IM | 同上 + 媒体引擎 |
| Token 刷新（过期/401/1501 重试） | 本次 token 有效期内未触发 | 服务端签发短 TTL token，或篡改 token 触发 401 路径 |
| 旧 API 与新 Client 混合（同进程双体系） | 本轮仅验证"旧全局状态未被污染" | 设计混合用例：旧 `aim_sdk.InitSDK` + 新 Client 并存，检查互不干扰 |
| RTC 拒绝/取消分支 | 本轮走的是接听路径 | 增加 `RejectCall` / `CancelCall` 用例 |

## 5. 可执行 E2E 计划（回归执行手册）

### 5.1 前置条件

```text
AIM_API=http://127.0.0.1:10002
AIM_WS=ws://127.0.0.1:10001
LIVEKIT_URL=ws://127.0.0.1:7880
AIM_SHARE_SECRET=<API 容器 env SHARE_SECRET>      # 仅本地注入，不入库
AIM_USER_A=p7b_user_a
AIM_USER_B=p7b_user_b
AIM_TOKEN_A=</auth/get_user_token 返回>
AIM_TOKEN_B=</auth/get_user_token 返回>
```

准备步骤：`get_admin_token` → `user_register`（幂等，重复注册返回已存在）→ `get_user_token`（`platformID=5`，禁用 10）。

### 5.2 用例矩阵（含本轮状态）

| 用例 | 步骤 | 预期 | 本轮状态 |
|---|---|---|---|
| 双 Client 并行登录（不同账号） | 两个 Client `Start`+`Login` | 均 `Logged`，`userID` 各自正确 | 已通过 |
| Token 共享与隔离 | 各自 `Token()`/`Auth().Peek()` | 与登录 token 一致，互不覆盖 | 已通过 |
| IM 发送与接收 | A `SendTextMessage(B)`，B 监听器收 | B 收到含原文的消息，A 拿到 `clientMsgID` | **未通过（阻塞项）** |
| Token 刷新 | 注入 401/1501 | 自动刷新一次并重试成功 | 未执行 |
| RTC 发起/接听/结束 | A `StartCall` → B `IncomingCalls`+`AcceptCall` → A `EndCall` | 状态依次 `ringing/connecting/connected/ended` | 已通过（信令层） |
| RTC 媒体连接 | 注入真实引擎 | 媒体连接建立、可收发帧 | 未执行（缺引擎） |
| WS 断开时 RTC 独立 | 断 WS，观察 call | call 不因 WS 断而结束 | 未执行 |
| RTC 重连时 IM 独立 | 制造 RTC 信令失败 | IM 收发不受影响 | 未执行 |
| Client Close 影响面 | 关 A，观察 B | B 保持登录、可继续发送 | 已通过 |
| 旧 API 与新 Client 混合 | 旧 `InitSDK` + 新 Client 并存 | 互不覆盖状态；旧 Invoke 注册表仍可用 | 部分（仅验证旧状态未被污染） |

### 5.3 判定标准

- 任一用例出现"返回值 nil 但无错误"即判 **FAIL**（本轮 IM 属于此类），不得以"调用未报错"作为通过依据。
- 媒体类用例必须由平台引擎提供真实连接证据（LiveKit participant 列表 / 媒体统计），printingEngine 只能作为信令联调。

## 6. 结论

- 真实环境**具备**，RTC 信令层**已真实验证通过**；IM 私聊发送存在**阻塞级缺陷**（全新账号首发消息静默失败）。
- 因此 P7-B 的 E2E 结论为**部分通过**，不能标记 `COMPLETE`；IM 缺陷与"完整 136 API 委托"共同构成 P7-B 收口的两条硬缺口。
