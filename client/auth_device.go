package client

import (
	"context"
	"strings"

	"aim/aim-sdk-core/aim_sdk"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/api"
	"aim/aim-sdk-core/pkg/network"
)

// 账户中心（已登录之后的 /auth 系列）的业务入口。
//
// 边界说明：**换取 Token** 的两步（/auth/logto/exchange、/auth/token/refresh）不在这里，
// 它们发生在还没有 AIM Access Token 的时候，本就应该由端上引导流程完成；
// 本文件覆盖的是持有 Access Token 之后的设备管理、多端设置同步与扫码授权，
// 这部分原先 Android 的 AimAuthApi 与 iOS 的 AuthRepository 各写一份 HTTP。

const (
	// authCodeInvalidArgument 是 SDK 本地入参校验码，沿用 4xxx 段与 Server 业务码区分。
	authCodeInvalidArgument int32 = 4201
)

func (i *IM) authContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	_, opCtx, cancel, err := i.withManager(ctx, func(m *aim_sdk.LoginMgr) bool { return m.User() != nil })
	if err != nil {
		return nil, nil, err
	}
	// 账户中心接口由服务端 requireAIM 校验，只认 Authorization: Bearer，
	// 与 IM 网关用的 token 头不是同一套，必须显式声明。
	//
	// 同时要关掉「鉴权失败即 SDK 自动登出」的联动：用 IM Token 登录的会话调
	// /auth/* 必然被拒（两套凭据体系），不能让一次设备列表刷新把 IM 会话踢掉。
	return network.WithoutSessionInvalidLogout(network.WithBearer(opCtx)), cancel, nil
}

// ListDevices 返回当前账号登录过的设备（含 is_current 标记与首末次登录时间）。
func (i *IM) ListDevices(ctx context.Context) ([]api.DeviceItem, error) {
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.ListDevices.Call(opCtx, &struct{}{})
	if err != nil {
		return nil, err
	}
	if res.Devices == nil {
		return []api.DeviceItem{}, nil
	}
	return res.Devices, nil
}

// ListDeviceEvents 是登录事件的补偿查询：sinceMillis 为 0 时不设下界，取服务端默认窗口。
func (i *IM) ListDeviceEvents(ctx context.Context, sinceMillis int64) (*api.DeviceEventsResp, error) {
	if sinceMillis < 0 {
		return nil, core.NewError(core.KindInvalidArgument, authCodeInvalidArgument, "", "auth: sinceMillis must be >= 0", nil)
	}
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.DeviceEvents.Call(opCtx, &api.DeviceEventsReq{SinceMs: sinceMillis})
	if err != nil {
		return nil, err
	}
	if res.Events == nil {
		res.Events = []api.DeviceEvent{}
	}
	return res, nil
}

// RevokeDevice 剔除指定设备：该设备的会话与 Token 全部失效。
func (i *IM) RevokeDevice(ctx context.Context, deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return core.NewError(core.KindInvalidArgument, authCodeInvalidArgument, "", "auth: deviceID is required", nil)
	}
	// device_id 直接进路径，禁止携带 '/'、'?' 等会被当成路径分隔或 query 的字符。
	if strings.ContainsAny(deviceID, "/?#% ") {
		return core.NewError(core.KindInvalidArgument, authCodeInvalidArgument, "", "auth: deviceID contains illegal character", nil)
	}
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	_, err = api.NewApi[struct{}, api.RevokeDeviceResp](api.RevokeDevicePathFor(deviceID)).Invoke(opCtx, &struct{}{})
	return err
}

// RevokeOtherDevices 下线除当前设备外的其它设备，当前设备保持登录。
func (i *IM) RevokeOtherDevices(ctx context.Context) (int, error) {
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return 0, err
	}
	defer cancel()
	res, err := api.RevokeOthers.Invoke(opCtx, &struct{}{})
	if err != nil {
		return 0, err
	}
	return res.RevokedDevices, nil
}

// LogoutAllDevices 撤销当前账号全部设备的会话（含本机）。
func (i *IM) LogoutAllDevices(ctx context.Context) (int, error) {
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return 0, err
	}
	defer cancel()
	res, err := api.LogoutAll.Invoke(opCtx, &struct{}{})
	if err != nil {
		return 0, err
	}
	return res.RevokedSessions, nil
}

// GetUserSettings 读取多端同步配置；从未写入过时 values 为空对象。
func (i *IM) GetUserSettings(ctx context.Context) (*api.UserSettings, error) {
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.GetSettings.Call(opCtx, &struct{}{})
	if err != nil {
		return nil, err
	}
	if res.Values == nil {
		res.Values = map[string]any{}
	}
	return res, nil
}

// SaveUserSettings 上传多端同步配置，返回服务端生成的文档（含统一的 updated_at）。
//
// 空 values 会被 Server 判为非法载荷，这里提前拦下，避免端上把「本地没东西可传」
// 变成一次 1001 ArgsError。
func (i *IM) SaveUserSettings(ctx context.Context, values map[string]any) (*api.UserSettings, error) {
	if len(values) == 0 {
		return nil, core.NewError(core.KindInvalidArgument, authCodeInvalidArgument, "", "auth: settings values is empty", nil)
	}
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	res, err := api.SaveSettings.Invoke(opCtx, &api.SaveSettingsReq{Values: values})
	if err != nil {
		return nil, err
	}
	if res.Values == nil {
		res.Values = map[string]any{}
	}
	return res, nil
}

// QRScan 把扫到的二维码票据交给服务端校验，返回待授权的目标设备信息（不自动登录）。
func (i *IM) QRScan(ctx context.Context, ticket string) (*api.QRScanResp, error) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return nil, core.NewError(core.KindInvalidArgument, authCodeInvalidArgument, "", "auth: qr ticket is required", nil)
	}
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()
	return api.QRScan.Invoke(opCtx, &api.QRScanReq{QRCode: ticket, Ticket: ticket})
}

// ConfirmQRLogin 确认或拒绝一次扫码登录；返回服务端的最新状态字符串。
func (i *IM) ConfirmQRLogin(ctx context.Context, qrLoginID string, approve bool) (string, error) {
	qrLoginID = strings.TrimSpace(qrLoginID)
	if qrLoginID == "" {
		return "", core.NewError(core.KindInvalidArgument, authCodeInvalidArgument, "", "auth: qrLoginID is required", nil)
	}
	action := "reject"
	if approve {
		action = "approve"
	}
	opCtx, cancel, err := i.authContext(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	res, err := api.QRConfirm.Invoke(opCtx, &api.QRConfirmReq{QRLoginID: qrLoginID, Action: action})
	if err != nil {
		return "", err
	}
	return res.Status, nil
}
