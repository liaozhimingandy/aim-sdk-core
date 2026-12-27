package api

// 账户中心（AIM Server 的 `/auth` 系列）中「已登录之后」的接口契约。
//
// 与 `/auth/logto/exchange`、`/auth/token/refresh` 的区别：那两个是**换取 Token**，
// 必须在拿到 AIM Access Token 之前调用，仍由各端自行完成；本文件覆盖的是
// 已经持有 AIM Access Token 之后的设备管理、多端设置同步与扫码授权，
// 这部分原先 Android / iOS 各写一份 HTTP，属于重复实现。

// DeviceItem 是「登录过的设备」一行，字段与 Server `authn.go:deviceItem` 一一对应。
type DeviceItem struct {
	DeviceID     string `json:"device_id"`
	DeviceType   string `json:"device_type"`
	DeviceName   string `json:"device_name"`
	Platform     string `json:"platform"`
	OSVersion    string `json:"os_version"`
	AppVersion   string `json:"app_version"`
	Status       string `json:"status"`
	IsCurrent    bool   `json:"is_current"`
	FirstLoginAt string `json:"first_login_at"`
	LastLoginAt  string `json:"last_login_at"`
	LastActiveAt string `json:"last_active_at"`
}

type DeviceListResp struct {
	Devices []DeviceItem `json:"devices"`
}

// DeviceEventsReq 是设备登录事件的补偿查询参数，SinceMs 为 0 表示不设下界。
type DeviceEventsReq struct {
	SinceMs int64 `json:"since_ms,omitempty"`
}

// DeviceEvent 是账号内设备登录/退出事件（BusinessNotification key=auth.device 的同一载荷）。
type DeviceEvent struct {
	EventID    string `json:"eventID"`
	Action     string `json:"action"`
	DeviceID   string `json:"device_id"`
	DeviceType string `json:"device_type"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	OSVersion  string `json:"os_version"`
	AppVersion string `json:"app_version"`
	Timestamp  int64  `json:"timestamp"`
}

type DeviceEventsResp struct {
	Events     []DeviceEvent `json:"events"`
	ServerTime int64         `json:"server_time"`
}

type RevokeDeviceResp struct {
	DeviceID string `json:"device_id"`
	Status   string `json:"status"`
}

type RevokeOthersResp struct {
	RevokedDevices int `json:"revoked_devices"`
}

type LogoutAllResp struct {
	RevokedSessions int `json:"revoked_sessions"`
}

// UserSettings 是保存在 im_user.ex.settings 的多端同步配置。
type UserSettings struct {
	Version   int            `json:"version"`
	UpdatedAt int64          `json:"updated_at"`
	Values    map[string]any `json:"values"`
}

type SaveSettingsReq struct {
	Values map[string]any `json:"values"`
}

// QRScanReq 兼容老客户端：Ticket 为空时 Server 回退读 QRCode。
type QRScanReq struct {
	QRCode string `json:"qr_code"`
	Ticket string `json:"ticket"`
}

type QRScanResp struct {
	QRLoginID  string `json:"qr_login_id"`
	Status     string `json:"status"`
	DeviceType string `json:"device_type"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	IP         string `json:"ip"`
	CreatedAt  string `json:"created_at"`
	ExpiresAt  string `json:"expires_at"`
}

type QRConfirmReq struct {
	QRLoginID string `json:"qr_login_id"`
	Action    string `json:"action"` // approve | reject
}

type QRStatusResp struct {
	Status string `json:"status"`
}

var (
	// 设备相关：列表与事件是 GET（Server 侧对 GET/POST 都要求 Bearer），其余为 POST。
	ListDevices  = newApiGet[struct{}, DeviceListResp]("/auth/devices")
	DeviceEvents = newApiGet[DeviceEventsReq, DeviceEventsResp]("/auth/devices/events")

	RevokeOthers = newApi[struct{}, RevokeOthersResp]("/auth/devices/revoke-others")
	LogoutAll    = newApi[struct{}, LogoutAllResp]("/auth/logout-all")

	// 设备剔除的路径带 device_id，统一由 RevokeDevicePathFor 拼接后交给 NewApi。
	GetSettings  = newApiGet[struct{}, UserSettings]("/auth/settings")
	SaveSettings = newApi[SaveSettingsReq, UserSettings]("/auth/settings")

	QRScan    = newApi[QRScanReq, QRScanResp]("/auth/qr/scan")
	QRConfirm = newApi[QRConfirmReq, QRStatusResp]("/auth/qr/confirm")
)

// RevokeDevicePathFor 只在这里做一次路径拼接，调用方不再各自写 fmt.Sprintf。
func RevokeDevicePathFor(deviceID string) string {
	return "/auth/devices/" + deviceID + "/revoke"
}
