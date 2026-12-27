package aim_sdk_callback

// OnEphemeralListener 是消息生命周期（阅后即焚 / 一次性查看）的统一事件回调。
//
// 为什么是单方法 + JSON：生命周期事件种类多（策略变更、开始计时、即将过期、已过期、
// 正文已清除、一次性查看成功/失败），按事件种类逐个开方法会让 Android / iOS 每加一种
// 事件都要改接口实现；这里沿用 SDK 既有「JSON 字符串回调」风格，平台端按 event 里的
// type 字段分流。
//
// 事件里只有 message_id / conversation_id / 状态 / 过期时间，**不包含消息正文**。
type OnEphemeralListener interface {
	// OnEphemeralEvent 收到的 JSON 形如：
	//   {"type":"lifecycle.started","conversation_id":"si_a_b","message_id":"...",
	//    "mode":"after_read","duration_seconds":30,"state":"ACTIVE",
	//    "status":"active","expire_at_ms":1767000000000,"event_time_ms":1766999970000}
	OnEphemeralEvent(eventJSON string)
}
