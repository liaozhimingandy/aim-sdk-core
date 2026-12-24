package utils

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// AIM ID Standard 1.0：客户端消息主键统一 UUIDv7。
//
// 为什么由 SDK 统一生成：
//   - 服务端幂等键是 (conversation_id, sender_id, client_msg_id)，如果各端各写一套生成规则
//     （Android 的 local-<uuid>、iOS 的 local-<uuid>、Web 的 c<timestamp><rand>），
//     一旦重试链路复用不上同一个 ID，就会在服务端产生重复消息；
//   - 统一成 UUIDv7 后，ID 本身时间有序，便于排障，也不再和用户 ID/时间戳耦合。
//
// 输出格式与 Server 完全一致：32 位小写十六进制、无短横线。

const (
	uuidV7MaxCounter = 1 << 12
)

var (
	uuidMu      sync.Mutex
	uuidLastMs  int64
	uuidCounter uint32
	uuidBackup  uint64
)

// NewUUIDv7 生成 32 位小写十六进制的 UUIDv7 字符串。
func NewUUIDv7() string {
	var b [16]byte
	ms := time.Now().UnixMilli()

	uuidMu.Lock()
	if ms > uuidLastMs {
		uuidLastMs = ms
		uuidCounter = 0
	} else {
		uuidCounter++
		if uuidCounter >= uuidV7MaxCounter {
			// 同一毫秒内计数用尽：把时间戳推进 1ms，保证严格单调，绝不回退或重复。
			uuidLastMs++
			uuidCounter = 0
		}
	}
	curMs := uuidLastMs
	c := uuidCounter
	uuidMu.Unlock()

	b[0] = byte(curMs >> 40)
	b[1] = byte(curMs >> 32)
	b[2] = byte(curMs >> 24)
	b[3] = byte(curMs >> 16)
	b[4] = byte(curMs >> 8)
	b[5] = byte(curMs)

	b[6] = 0x70 | byte((c>>8)&0x0f)
	b[7] = byte(c)

	if _, err := rand.Read(b[8:]); err != nil {
		uuidMu.Lock()
		uuidBackup++
		seed := uuidBackup
		uuidMu.Unlock()
		for i := 8; i < 16; i++ {
			b[i] = byte(seed >> (8 * (15 - i)))
		}
	}
	b[8] = (b[8] & 0x3f) | 0x80

	return hex.EncodeToString(b[:])
}

// NewLocalPendingMsgID 生成"本地待发送消息"的临时 ID。
// 与服务端 client_msg_id 同格式（UUIDv7），只是加了 local_ 前缀便于日志区分：
// 本地占位行在服务端确认后用真实的 client_msg_id 覆盖，两者不会再出现两套格式。
func NewLocalPendingMsgID() string {
	return "local_" + NewUUIDv7()
}
