package rtc

import "time"

// tokenExpiringLead 是 Token 即将过期事件的默认提前量：TTL 600s 时在到期前 60s 通知上层刷新/重建。
const tokenExpiringLead = 60 * time.Second

// tokenExpiringDelay 计算从 now 到触发「Token 即将过期」事件的等待时长。
//   - exp 无效或已过期：不触发（false）；
//   - 剩余时间 > lead：在到期前 lead 触发；
//   - 剩余时间 <= lead（短 TTL / 临近过期）：在剩余时间的一半处触发，保证事件仍早于过期；
//     若已经在 lead 窗口内且剩余时间很短，delay 最小为 0（立即触发）。
func tokenExpiringDelay(expiresAt, now time.Time, lead time.Duration) (time.Duration, bool) {
	if expiresAt.IsZero() || !expiresAt.After(now) {
		return 0, false
	}
	if lead <= 0 {
		lead = tokenExpiringLead
	}
	remaining := expiresAt.Sub(now)
	fireAt := remaining - lead
	if fireAt <= 0 {
		fireAt = remaining / 2
	}
	if fireAt < 0 {
		fireAt = 0
	}
	return fireAt, true
}
