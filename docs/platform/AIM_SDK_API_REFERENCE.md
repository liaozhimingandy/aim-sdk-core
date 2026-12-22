# AIM SDK 统一 API 参考（`aim.v1`）

版本：`26.12.1-beta`（协议 `aim.v1`）
唯一真源：`bindings/unified/protocol.go` + `core.go`；机器可读清单：`spec/aim-protocol.json`（`go run ./tools/genprotocol`）。

## 统一模型

所有平台共享同一个开发者模型，只有命名习惯差异（Web/RN 用 camelCase，Swift/Kotlin 用语言惯例，Dart 用 camelCase）：

```
AIMClient
├── auth        登录 / 登出 / setToken
├── user        self
├── device      本机设备信息（Web 暴露 status 派生）
├── im          sendText / history / conversations / friends / groups / qr / invoke
├── rtc         一对一通话 + media 子命名空间
├── group       群通话
├── events      事件订阅（返回退订/取消句柄）
└── lifecycle   前后台、页面卸载、close
```

调用语义在五个平台一致：`call(method, argsObject) → 结果对象或数组`；失败统一为「错误码 + kind + message + retryable」。

## 方法清单

当前 `aim.v1` 共注册 **76** 个方法，完整机器可读清单见 `spec/aim-protocol.json`。下表列出核心 IM/RTC 方法；QR / Invite 邀请方法见下一节。

| # | 方法 | 参数 | 返回 | 主要错误 |
|---|------|------|------|----------|
| 1 | `client.status` | `{}` | `{protocol,handle,initialized,state,login,userID,deviceID}` | 4002 |
| 2 | `auth.login` | `{userID,token}` | `{userID,login,deviceID}` | 4001/4003/1507*(服务端) |
| 3 | `auth.logout` | `{}` | `{login:0}` | 4003 |
| 4 | `auth.setToken` | `{token,expiresAt?}` | `{}` | 4001/4003 |
| 5 | `client.close` | `{}` | `{}` | 4002 |
| 6 | `user.self` | `{}` | `{userID,deviceID,login,state}` | 4002 |
| 7 | `im.sendText` | `{recvID,text}` | 消息对象 `{clientMsgID,serverMsgID,seq,text,...}` | 4001/1405*(陌生人策略) |
| 8 | `im.history` | `{conversationID,startClientMsgID?,count?}` | `{messageList,isEnd}` | 4001 |
| 9 | `im.conversations` | `{}` | 数组 | — |
| 10 | `im.friends` | `{}` | 数组 | — |
| 11 | `im.groups` | `{}` | 数组 | — |
| 12 | `im.invoke` | `{method,args}`（`args` 为 JSON 数组字符串） | 旧注册表原样 JSON | 4005 |
| 13 | `rtc.startCall` | `{calleeID,callType}`（1 音频 / 2 视频） | `CallDTO` | 1804/1809/1811 |
| 14 | `rtc.acceptCall` | `{callID}` | `CallDTO` | 1801/1802 |
| 15 | `rtc.rejectCall` | `{callID,reason?}` | `CallDTO` | 1801/1802 |
| 16 | `rtc.cancelCall` | `{callID}` | `CallDTO` | 1801/1802 |
| 17 | `rtc.endCall` | `{callID,reason?}` | `CallDTO` | 1801/1802 |
| 18 | `rtc.getState` | `{callID}` | `CallDTO` | 1801 |
| 19 | `rtc.activeCall` | `{}` | `CallDTO` 或 `{}` | — |
| 20 | `rtc.participants` | `{}` | 数组（`{userID,identity,deviceID}`） | — |
| 21 | `rtc.incomingCalls` | `{}` | 数组 | — |
| 22 | `rtc.media.microphone` | `{enabled}` | `{}` | 1820/1821 |
| 23 | `rtc.media.camera` | `{enabled}` | `{}` | 1820/1821 |
| 24 | `rtc.media.speaker` | `{enabled}` | `{}` | 1820/1821 |
| 25 | `rtc.media.switchCamera` | `{}` | `{}` | 1821 |
| 26 | `rtc.media.videoQuality` | `{quality}` | `{}` | 1821 |
| 27 | `rtc.media.devices` | `{}` | `{devices:[{deviceID,label,kind}]}` | 1821 |
| 28 | `rtc.media.state` | `{}` | `{state}` | — |
| 29 | `rtc.group.start` | `{groupID,inviteUserIDs,callType}` | `GroupCallDTO` | 1809/1810/1811/1812/1813 |
| 30 | `rtc.group.invite` | `{callID,userIDs}` | 被邀请用户数组 | 1803/1809/1810 |
| 31 | `rtc.group.accept` | `{callID}` | `GroupCallDTO` | 1801/1802 |
| 32 | `rtc.group.reject` | `{callID,reason?}` | `GroupCallDTO` | 1801/1802 |
| 33 | `rtc.group.join` | `{callID}` | `GroupCallDTO` | 1810/1812 |
| 34 | `rtc.group.leave` | `{callID,reason?}` | `GroupCallDTO` | 1801 |
| 35 | `rtc.group.end` | `{callID,reason?}` | `GroupCallDTO` | 1803 |
| 36 | `rtc.group.remove` | `{callID,userID,reason?}` | `GroupCallDTO` | 1803/1809 |
| 37 | `rtc.group.state` | `{callID}` | `GroupCallDTO` | 1809 |
| 38 | `rtc.group.participants` | `{callID}` | 数组 | 1809 |
| 39 | `rtc.group.active` | `{}` | `GroupCallDTO` 或 `{}` | — |
| 40 | `rtc.group.incoming` | `{}` | 数组 | — |
| 41 | `rtc.group.mediaState` | `{}` | `{state}` | — |

> 标注 `*` 的为服务端业务码（如 `1405 StrangerMsgRequestPending`、`1507` Token 失效），由服务端返回、Core 透传，不在 SDK 本地错误码表内。

## QR / Invite 邀请方法（8）

详见 `docs/platform/AIM_QR_INVITE.md`。

| # | 方法 | 参数 | 返回 | 主要错误 |
|---|------|------|------|----------|
| 1 | `im.createFriendInvite` | `{}` | `{token,uri,invite,reused,revokedOld}` | 4001/4003 |
| 2 | `im.refreshFriendInvite` | `{}` | `{token,uri,invite,reused,revokedOld}` | 4001/4003 |
| 3 | `im.createGroupInvite` | `{groupID,expireAt?,expireSeconds?,usageLimit?,approvalRequired?}` | `{token,uri,invite,reused,revokedOld}` | 4001/1905/1906 |
| 4 | `im.resolveInvite` | `{token}` 或 `{uri}`（Token 或邀请链接） | `{inviteType,inviteStatus,targetID,user?,group?,approvalRequired,expireAt,usageLimit,remainingUses}` | 4001/1901–1904 |
| 5 | `im.acceptFriendInvite` | `{token}` 或 `{uri}`，可选 `{reqMsg,ex}` | `{status,targetUserID,needApproval}` | 4001/1901–1907 |
| 6 | `im.acceptGroupInvite` | `{token}` 或 `{uri}`，可选 `{reqMsg,ex}` | `{status,groupID,needApproval}` | 4001/1901–1906/1908–1910 |
| 7 | `im.revokeInvite` | `{inviteID}`（兼容 `{id}`） | `{revoked}` | 4001/1901/1905 |
| 8 | `im.getInviteList` | `{page?,pageSize?,inviteType?,status?}` | `{total,list}` | 4001 |

平台调用入口：Android `client.im.createFriendInvite()` 等；iOS `client.qr.createFriendInvite()` 或 `client.im.qr.createFriendInvite()`；Web/RN/Flutter 使用 `call("im.createFriendInvite", {})` 等统一方法名。

## 错误码

| 码 | 名称 | 含义 | 可重试 |
|----|------|------|--------|
| 0 | ok | 成功 | — |
| 4001 | invalid_argument | 参数非法/JSON 解析失败 | 否 |
| 4002 | not_initialized | 未 `initialize`/`open` | 否 |
| 4003 | not_logged_in | 未登录 | 否 |
| 4004 | already_initialized | 重复初始化 | 否 |
| 4005 | unknown_method | 未知方法 | 否 |
| 4099 | internal | 内部错误 | 视情况 |
| 1801 | call_not_found | 通话不存在 | 否 |
| 1802 | illegal_transition | 状态机不允许 | 否 |
| 1803 | no_permission | 非群主/无权限 | 否 |
| 1804 | call_busy | 已在通话中 | 是（稍后） |
| 1805 | call_terminated | 通话已结束 | 否 |
| 1806 | rtc_disabled | 未启用 RTC | 否 |
| 1807 | rtc_invalid_args | RTC 参数非法 | 否 |
| 1808 | device_unauthorized | 设备未授权 | 否 |
| 1809 | group_call_not_found | 群通话不存在 | 否 |
| 1810 | group_call_full | 人数已满（上限 9 在场） | 是 |
| 1811 | group_call_active | 群内已有进行中的通话 | 是 |
| 1812 | not_group_member | 非群成员 | 否 |
| 1813 | group_forbidden | 群权限不足 | 否 |
| 1820 | engine_not_ready | 媒体引擎未就绪 | 是 |
| 1821 | media_not_connected | 媒体未连接 | 是 |
| 1901 | invite_not_found | 邀请不存在 | 否 |
| 1902 | invite_expired | 邀请已过期 | 否 |
| 1903 | invite_revoked | 邀请已撤销 | 否 |
| 1904 | invite_exhausted | 邀请次数已耗尽 | 否 |
| 1905 | invite_no_permission | 无权限创建或撤销邀请 | 否 |
| 1906 | invite_target_not_found | 好友或群目标不存在 | 否 |
| 1907 | friend_request_exists | 已存在待处理好友申请 | 否 |
| 1908 | group_member_exists | 已经是群成员 | 否 |
| 1909 | group_full | 群成员已满 | 否 |
| 1910 | group_member_banned | 用户被群封禁 | 否 |

## 事件

封装：`{protocol:"aim.v1", handle, seq, category, type, key, at, payload}`。

| type | category | payload 要点 |
|------|----------|--------------|
| `im.message.new` | im | 新消息（含 `clientMsgID/serverMsgID/seq/text`） |
| `im.message.offline` | im | 离线同步消息批次 |
| `im.conn.connecting` / `im.conn.connected` / `im.conn.failed` / `im.conn.kicked_offline` | im | 连接状态 |
| `rtc.call.started` / `rtc.call.accepted` / `rtc.call.connected` / `rtc.call.ended` / `rtc.call.failed` | rtc | `CallDTO` |
| `rtc.call.incoming` | rtc | `CallDTO` |
| `rtc.group.call.incoming` / `rtc.group.call.invited` / `rtc.group.call.accepted` / `rtc.group.call.rejected` / `rtc.group.call.ended` | rtc | `GroupCallDTO` |
| `rtc.group.call.participant_joined` / `rtc.group.call.participant_left` / `rtc.group.call.full` | rtc | `GroupCallDTO` |
| `rtc.media.connected` / `rtc.media.disconnected` / `rtc.media.failed` | rtc | `{kind,...}` |
| `rtc.token.expiring` | rtc | 剩余时间 |
| `sdk.initialized` / `sdk.login` / `sdk.logout` / `sdk.closed` / `sdk.rtc_ready` | system | 生命周期 |

退订语义：Web 返回 `unsubscribe` 函数；iOS 返回 `AIMEventSubscription`（`cancel()`）；Android 取消 `Flow` 收集的 `Job`；Flutter `StreamSubscription.cancel()`；RN 调用返回的退订函数。`close()` 后不得再收到任何事件。

## 各平台映射（同一方法）

| 方法 | Web | iOS | Android | Flutter | RN |
|------|-----|-----|---------|---------|-----|
| `auth.login` | `client.login({userID,token})` | `client.login(userID:token:)` | `client.login(userID, token)` | `client.login(userID:, token:)` | `client.login(userID, token)` |
| `im.sendText` | `client.im.sendText(recvID,text)` | `client.im.sendText(recvID:text:)` | `client.im.sendText(recvID, text)` | `client.im.sendText(recvID:, text:)` | `client.im.sendText(recvID, text)` |
| `rtc.startCall` | `client.rtc.startCall(calleeID,callType)` | `client.rtc.startCall(calleeID:callType:)` | `client.rtc.startCall(calleeID, callType)` | `client.rtc.startCall(calleeID:, callType:)` | `client.rtc.startCall(calleeID, callType)` |
| `rtc.group.start` | `client.group.start(...)` | `client.group.start(groupID:invite:callType:)` | `client.group.start(groupID, invite, callType)` | `client.group.start(groupID:, invite:, callType:)` | `client.group.start(groupID, invite, callType)` |
| `im.createFriendInvite` | `client.call("im.createFriendInvite", {})` | `client.qr.createFriendInvite()` | `client.im.createFriendInvite()` | `client.call("im.createFriendInvite")` | `client.call("im.createFriendInvite")` |
| `im.resolveInvite` | `client.call("im.resolveInvite", {token})` | `client.qr.resolveInvite(tokenOrURI:)` | `client.im.resolveInvite(tokenOrUri)` | `client.call("im.resolveInvite", {"token": ...})` | `client.call("im.resolveInvite", {token})` |
| `im.getInviteList` | `client.call("im.getInviteList", {page,pageSize})` | `client.qr.getInviteList(page:pageSize:inviteType:status:)` | `client.im.getInviteList(page, pageSize, inviteType, status)` | `client.call("im.getInviteList", {...})` | `client.call("im.getInviteList", {...})` |
| `close` | `client.close()` | `client.close()` (async) | `client.close()` (suspend) | `client.close()` | `client.close()` |

命名差异只影响书写方式，不影响参数名、业务语义、返回结构与错误码。

