// Package rtc 是 aim-sdk-core 内的 RTC 通话核心：负责 AIM 业务通话状态机、
// 通话生命周期管理、事件分发与媒体引擎抽象。
//
// 边界约定：
//   - AIM Server 是通话状态的唯一权威来源（call_id、room、参与者身份都由服务端生成/校验）。
//   - 媒体面由 LiveKit 承担，本包不实现 WebRTC，只通过 MediaEngine 接口与平台 SDK 对接。
//   - 平台层（Web / iOS / Android / 桌面）实现 MediaEngine，并把连接/参与者事件回灌给本包。
package rtc
