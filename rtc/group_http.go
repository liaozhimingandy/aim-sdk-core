package rtc

import (
	"context"
	"encoding/json"
)

// 本文件是 HTTPClient 对 GroupSignaling 的实现，复用 rtc/client.go 的 post / mapServerError。
// 所有接口路径均为 /rtc/group/*，与单人 /rtc/* 并列，走同一个 AIM Server HTTP API 与用户 token。

var _ GroupSignaling = (*HTTPClient)(nil)

func (c *HTTPClient) StartGroupCall(ctx context.Context, groupID string, callType CallType, deviceID string, inviteUserIDs []string) (*ServerGroupCall, *JoinToken, error) {
	body := map[string]any{"groupID": groupID, "callType": int16(callType), "deviceID": deviceID}
	if len(inviteUserIDs) > 0 {
		body["inviteUserIDs"] = inviteUserIDs
	}
	data, err := c.post(ctx, "/rtc/group/start_call", body)
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call ServerGroupCall `json:"call"`
		Join *JoinToken      `json:"join"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, out.Join, nil
}

func (c *HTTPClient) InviteGroupParticipants(ctx context.Context, callID string, userIDs []string) ([]*ServerGroupMember, error) {
	data, err := c.post(ctx, "/rtc/group/invite", map[string]any{"callID": callID, "userIDs": userIDs})
	if err != nil {
		return nil, err
	}
	var out struct {
		Members []*ServerGroupMember `json:"members"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out.Members, nil
}

func (c *HTTPClient) AcceptGroupCall(ctx context.Context, callID, deviceID string) (*ServerGroupCall, *ServerGroupMember, error) {
	data, err := c.post(ctx, "/rtc/group/accept_call", map[string]any{"callID": callID, "deviceID": deviceID})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call   ServerGroupCall   `json:"call"`
		Member ServerGroupMember `json:"member"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, &out.Member, nil
}

func (c *HTTPClient) RejectGroupCall(ctx context.Context, callID, deviceID, reason string) (*ServerGroupCall, *ServerGroupMember, error) {
	data, err := c.post(ctx, "/rtc/group/reject_call", map[string]any{"callID": callID, "deviceID": deviceID, "reason": reason})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call   ServerGroupCall   `json:"call"`
		Member ServerGroupMember `json:"member"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, &out.Member, nil
}

func (c *HTTPClient) JoinGroupCall(ctx context.Context, callID, deviceID string) (*ServerGroupCall, *JoinToken, error) {
	data, err := c.post(ctx, "/rtc/group/join_call", map[string]any{"callID": callID, "deviceID": deviceID})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call ServerGroupCall `json:"call"`
		Join *JoinToken      `json:"join"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, out.Join, nil
}

func (c *HTTPClient) LeaveGroupCall(ctx context.Context, callID, deviceID, reason string) (*ServerGroupCall, error) {
	data, err := c.post(ctx, "/rtc/group/leave_call", map[string]any{"callID": callID, "deviceID": deviceID, "reason": reason})
	if err != nil {
		return nil, err
	}
	var out struct {
		Call ServerGroupCall `json:"call"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out.Call, nil
}

func (c *HTTPClient) EndGroupCall(ctx context.Context, callID, reason string) (*ServerGroupCall, error) {
	data, err := c.post(ctx, "/rtc/group/end_call", map[string]any{"callID": callID, "reason": reason})
	if err != nil {
		return nil, err
	}
	var out struct {
		Call ServerGroupCall `json:"call"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out.Call, nil
}

func (c *HTTPClient) RemoveGroupCallMember(ctx context.Context, callID, targetUserID, reason string) (*ServerGroupCall, error) {
	data, err := c.post(ctx, "/rtc/group/remove_member", map[string]any{"callID": callID, "userID": targetUserID, "reason": reason})
	if err != nil {
		return nil, err
	}
	var out struct {
		Call ServerGroupCall `json:"call"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out.Call, nil
}

func (c *HTTPClient) GetGroupCallState(ctx context.Context, callID string) (*ServerGroupCall, []*ServerGroupMember, error) {
	data, err := c.post(ctx, "/rtc/group/get_call_state", map[string]any{"callID": callID})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call    ServerGroupCall      `json:"call"`
		Members []*ServerGroupMember `json:"members"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, out.Members, nil
}

func (c *HTTPClient) GetGroupCallParticipants(ctx context.Context, callID string) ([]*ServerGroupMember, error) {
	data, err := c.post(ctx, "/rtc/group/get_participants", map[string]any{"callID": callID})
	if err != nil {
		return nil, err
	}
	var out struct {
		Members []*ServerGroupMember `json:"members"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out.Members, nil
}

func (c *HTTPClient) ListIncomingGroupCalls(ctx context.Context) ([]*ServerGroupCall, error) {
	data, err := c.post(ctx, "/rtc/group/get_incoming_calls", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Calls []*ServerGroupCall `json:"calls"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out.Calls, nil
}

func (c *HTTPClient) ReportGroupConnection(ctx context.Context, callID, deviceID, state string) (*ServerGroupCall, *ServerGroupMember, error) {
	data, err := c.post(ctx, "/rtc/group/report_connection", map[string]any{"callID": callID, "deviceID": deviceID, "state": state})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call   ServerGroupCall   `json:"call"`
		Member ServerGroupMember `json:"member"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, &out.Member, nil
}
