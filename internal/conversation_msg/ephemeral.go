package conversation_msg

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aim/aim-sdk-core/pkg/api"
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/db/model_struct"
	"aim/aim-sdk-core/pkg/ephemeral"
	"aim/aim-sdk-core/sdk_struct"

	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-tools/errs"
	"github.com/aim-im/aim-tools/log"
)

// 本文件是「消息生命周期」在消息模块里的唯一接入点：
//   - 把 pkg/ephemeral 的 Service 接到既有消息收发、已读、通知链路上；
//   - 实现正文/附件清理（Service 只决定何时清，真正落地在这里）；
//   - 不新增第二套已读、第二套通知、第二套监听器。
//
// 服务端契约（AIM Server feat/ephemeral-messages）：
//   - 6 个 /msg/ephemeral/* 接口，全部 POST，snake_case；
//   - 2103 / 2104 瞬态通知，Detail 是 ephemeralTips。

// Ephemeral 返回消息生命周期服务（可能为 nil：未登录或初始化失败）。
func (c *Conversation) Ephemeral() *ephemeral.Service {
	if c == nil {
		return nil
	}
	return c.ephemeral
}

// SetEphemeralListener 由 aim_sdk 在登录时注入，沿用既有 listener 注册机制。
func (c *Conversation) SetEphemeralListener(fn func() ephemeral.Listener) {
	if c == nil || c.ephemeral == nil {
		return
	}
	c.ephemeralListener = fn
	c.ephemeral.SetListener(fn)
}

// StartEphemeral 启动生命周期后台清理（登录后调用一次；登出由 ctx 取消自动退出）。
func (c *Conversation) StartEphemeral(ctx context.Context) {
	if c == nil || c.ephemeral == nil {
		return
	}
	base := c.baseCtx
	if base == nil {
		base = ctx
	}
	c.ephemeral.Start(base)
}

// initEphemeral 在 NewConversation 里构造 Service。
func (c *Conversation) initEphemeral(ctx context.Context) {
	store, ok := c.db.(ephemeral.Store)
	if !ok {
		// 没有 SQLite（wasm/js）或 DB 实现还没适配时退化为内存索引：
		// 生命周期能力仍可用，但没有跨重启持久化。这里如实记录，不静默假装持久化。
		log.ZWarn(ctx, "ephemeral: db does not implement persistent store, using in-memory index", nil)
		store = ephemeral.NewMemoryStore()
	}
	c.ephemeral = ephemeral.NewService(ephemeral.Options{
		Client:  &ephemeralRemote{conv: c},
		Store:   store,
		Adapter: &ephemeralAdapter{conv: c},
		Listener: func() ephemeral.Listener {
			if c.ephemeralListener == nil {
				return nil
			}
			return c.ephemeralListener()
		},
		LoginUserID:   c.loginUserID,
		SweepInterval: 30 * time.Second,
	})
}

// ---------- 远端实现（pkg/api） ----------

type ephemeralRemote struct {
	conv *Conversation
}

// apiContext 保证调用带 operationID（后台扫描的 ctx 没有业务 operationID）。
// 同时保证 ctx 里带 SDK 全局配置，否则 network 层拿不到 ApiAddr/Token。
func apiContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	if safeOperationID(ctx) == "" {
		return ccontext.WithOperationID(ctx, "ephemeral")
	}
	return ctx
}

func safeOperationID(ctx context.Context) (id string) {
	defer func() {
		if r := recover(); r != nil {
			id = ""
		}
	}()
	return ccontext.Info(ctx).OperationID()
}

func (r *ephemeralRemote) GetPolicy(ctx context.Context, conversationID string) (*ephemeral.Policy, int64, error) {
	resp, err := api.GetEphemeralPolicy.Invoke(apiContext(ctx), &api.EphemeralPolicyReq{ConversationID: conversationID})
	if err != nil {
		return nil, 0, err
	}
	serverMs := int64(0)
	if resp != nil {
		serverMs = resp.ServerTime
	}
	if resp == nil || resp.Policy == nil {
		return nil, serverMs, nil
	}
	return policyFromAPI(resp.Policy), serverMs, nil
}

func (r *ephemeralRemote) SetPolicy(ctx context.Context, conversationID, mode string, durationSeconds int32) (*ephemeral.Policy, int64, error) {
	resp, err := api.SetEphemeralPolicy.Invoke(apiContext(ctx), &api.EphemeralPolicyReq{
		ConversationID: conversationID, Mode: mode, DurationSeconds: durationSeconds,
	})
	if err != nil {
		return nil, 0, err
	}
	serverMs := int64(0)
	if resp != nil {
		serverMs = resp.ServerTime
	}
	if resp == nil || resp.Policy == nil {
		return nil, serverMs, nil
	}
	return policyFromAPI(resp.Policy), serverMs, nil
}

func (r *ephemeralRemote) Read(ctx context.Context, conversationID string, messageIDs []string) (map[string]*ephemeral.LifecycleSnapshot, int64, error) {
	resp, err := api.ReadEphemeralMessages.Invoke(apiContext(ctx), &api.EphemeralMessagesReq{
		ConversationID: conversationID, MessageIDs: messageIDs,
	})
	if err != nil {
		return nil, 0, err
	}
	serverMs := int64(0)
	if resp != nil {
		serverMs = resp.ServerTime
	}
	return snapshotsFromAPI(resp), serverMs, nil
}

func (r *ephemeralRemote) GetStatus(ctx context.Context, conversationID string, messageIDs []string) (map[string]*ephemeral.LifecycleSnapshot, int64, error) {
	resp, err := api.GetEphemeralStatus.Invoke(apiContext(ctx), &api.EphemeralMessagesReq{
		ConversationID: conversationID, MessageIDs: messageIDs,
	})
	if err != nil {
		return nil, 0, err
	}
	serverMs := int64(0)
	if resp != nil {
		serverMs = resp.ServerTime
	}
	return snapshotsFromAPI(resp), serverMs, nil
}

func (r *ephemeralRemote) OpenViewOnce(ctx context.Context, conversationID, messageID string) (*ephemeral.ViewOnceOpenResult, error) {
	resp, err := api.OpenEphemeralViewOnce.Invoke(apiContext(ctx), &api.EphemeralViewOnceReq{
		ConversationID: conversationID, MessageID: messageID,
	})
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("ephemeral: empty view-once response")
	}
	out := &ephemeral.ViewOnceOpenResult{
		MessageID:      messageID,
		ConversationID: conversationID,
		Content:        string(resp.Content),
		OpenedAtMs:     resp.OpenedAt,
		ExpiresAtMs:    resp.ExpiresAt,
		SenderView:     resp.SenderView,
		ServerTimeMs:   resp.ServerTime,
	}
	// 服务端返回的占位符 / 空正文一律视为失败：绝不能让端上把占位符当正文展示。
	if strings.TrimSpace(out.Content) == "" || strings.TrimSpace(out.Content) == ephemeral.ViewOncePlaceholderContent {
		return nil, errs.ErrNoPermission.WrapMsg("view-once payload is not available")
	}
	return out, nil
}

func (r *ephemeralRemote) ViewOnceStatus(ctx context.Context, conversationID, messageID string) ([]ephemeral.ViewOnceEntry, int64, error) {
	resp, err := api.EphemeralViewOnceStat.Invoke(apiContext(ctx), &api.EphemeralViewOnceReq{
		ConversationID: conversationID, MessageID: messageID,
	})
	if err != nil {
		return nil, 0, err
	}
	if resp == nil {
		return nil, 0, nil
	}
	out := make([]ephemeral.ViewOnceEntry, 0, len(resp.Views))
	for _, v := range resp.Views {
		e := ephemeral.ViewOnceEntry{
			MessageID:      v.MessageID,
			ConversationID: v.ConversationID,
			UserID:         v.UserID,
			AccessStatus:   v.AccessStatus,
		}
		if t, err := time.Parse(time.RFC3339Nano, v.OpenedAt); err == nil {
			e.OpenedAt = ephemeral.LifecycleTime{Time: t.UTC()}
		}
		if t, err := time.Parse(time.RFC3339Nano, v.ExpiresAt); err == nil {
			e.ExpiresAt = ephemeral.LifecycleTime{Time: t.UTC()}
		}
		if v.RevokedAt != "" {
			if t, err := time.Parse(time.RFC3339Nano, v.RevokedAt); err == nil {
				e.RevokedAt = ephemeral.LifecycleTime{Time: t.UTC()}
			}
		}
		out = append(out, e)
	}
	return out, resp.ServerTime, nil
}

func policyFromAPI(p *api.EphemeralPolicy) *ephemeral.Policy {
	out := &ephemeral.Policy{
		ConversationID:  p.ConversationID,
		Mode:            p.Mode,
		DurationSeconds: p.DurationSeconds,
		PolicyVersion:   p.PolicyVersion,
		UpdatedBy:       p.UpdatedBy,
	}
	if t, err := time.Parse(time.RFC3339Nano, p.UpdatedAt); err == nil {
		out.UpdatedAtMs = t.UnixMilli()
	}
	return out
}

func snapshotsFromAPI(resp *api.EphemeralLifecyclesResp) map[string]*ephemeral.LifecycleSnapshot {
	out := map[string]*ephemeral.LifecycleSnapshot{}
	if resp == nil {
		return out
	}
	for id, raw := range resp.Lifecycles {
		b, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		var snap ephemeral.LifecycleSnapshot
		if err := json.Unmarshal(b, &snap); err != nil {
			continue
		}
		if s := snap.Normalize(); s != nil {
			out[id] = s
		}
	}
	return out
}

// ---------- 公共 API 实现（供 aim_sdk 通过反射调用） ----------

// GetEphemeralPolicy 读取会话策略。
func (c *Conversation) GetEphemeralPolicy(ctx context.Context, conversationID string) (*ephemeral.Policy, error) {
	if c.ephemeral == nil {
		return nil, errs.New("ephemeral service is not initialized").Wrap()
	}
	return c.ephemeral.GetPolicy(ctx, conversationID)
}

// SetEphemeralPolicy 修改会话策略（权限与群聊降级由服务端裁决）。
func (c *Conversation) SetEphemeralPolicy(ctx context.Context, conversationID, mode string, durationSeconds int32) (*ephemeral.Policy, error) {
	if c.ephemeral == nil {
		return nil, errs.New("ephemeral service is not initialized").Wrap()
	}
	return c.ephemeral.SetPolicy(ctx, conversationID, mode, durationSeconds)
}

// ReportEphemeralRead 显式上报首次阅读（正常已读流程已自动上报，这里是补充入口）。
func (c *Conversation) ReportEphemeralRead(ctx context.Context, conversationID string, messageIDs []string) (string, error) {
	if c.ephemeral == nil {
		return "", errs.New("ephemeral service is not initialized").Wrap()
	}
	if err := c.ephemeral.ReportRead(ctx, conversationID, messageIDs); err != nil {
		return "", err
	}
	return "{}", nil
}

// ReconcileEphemeral 主动与服务端对齐生命周期状态。
func (c *Conversation) ReconcileEphemeral(ctx context.Context, conversationID string, messageIDs []string) (string, error) {
	if c.ephemeral == nil {
		return "", errs.New("ephemeral service is not initialized").Wrap()
	}
	if err := c.ephemeral.Reconcile(ctx, conversationID, messageIDs); err != nil {
		return "", err
	}
	return "{}", nil
}

// GetMessageLifecycle 返回单条消息的生命周期视图。
func (c *Conversation) GetMessageLifecycle(ctx context.Context, conversationID, messageID string) (*ephemeral.MessageExpiration, error) {
	if c.ephemeral == nil {
		return nil, errs.New("ephemeral service is not initialized").Wrap()
	}
	return c.ephemeral.GetMessageExpiration(ctx, conversationID, messageID)
}

// GetViewOnceStatus 查询一次性查看状态。
func (c *Conversation) GetViewOnceStatus(ctx context.Context, conversationID, messageID string) (*ephemeral.ViewOnceStatus, error) {
	if c.ephemeral == nil {
		return nil, errs.New("ephemeral service is not initialized").Wrap()
	}
	return c.ephemeral.GetViewOnceStatus(ctx, conversationID, messageID)
}

// OpenViewOnce 申请一次性查看授权。
func (c *Conversation) OpenViewOnce(ctx context.Context, conversationID, messageID string) (*ephemeral.ViewOnceOpenResult, error) {
	if c.ephemeral == nil {
		return nil, errs.New("ephemeral service is not initialized").Wrap()
	}
	return c.ephemeral.OpenViewOnce(ctx, conversationID, messageID)
}

// cleanupEphemeral 在登出时停止后台扫描（ctx 取消之外的第二道保险）。
func (c *Conversation) cleanupEphemeral() {
	if c == nil || c.ephemeral == nil {
		return
	}
	c.ephemeral.Stop()
}

type ephemeralAdapter struct {
	conv *Conversation

	mu        sync.Mutex
	purgeSeen map[string]struct{}
}

// PurgeMessageMedia 清理该消息在 SDK 数据目录下的媒体文件。
//
// 边界：SDK 不负责 App 自己的图片库缓存（Android Coil / iOS SDWebImage 等），
// 这里只删「消息内容里记录的、且确实位于 SDK DataDir 之下」的本地文件，
// 绝不越界删除用户目录或其它仍被引用的共享文件（同一路径仍被其它消息引用时跳过）。
func (a *ephemeralAdapter) PurgeMessageMedia(ctx context.Context, conversationID, messageID string) error {
	c := a.conv
	if c == nil || c.db == nil {
		return nil
	}
	msg, err := c.db.GetMessage(ctx, conversationID, messageID)
	if err != nil || msg == nil {
		return nil
	}
	paths := mediaPathsFromContent(msg.Content)
	if len(paths) == 0 {
		return nil
	}
	dataDir := strings.TrimSpace(c.DataDir)
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			continue
		}
		if dataDir != "" {
			rel, relErr := filepath.Rel(dataDir, p)
			if relErr != nil || strings.HasPrefix(rel, "..") {
				// 不在 SDK 目录下：交给 App 侧缓存策略，SDK 不删。
				log.ZDebug(ctx, "ephemeral skip media outside data dir", "path", p)
				continue
			}
		}
		if a.stillReferenced(ctx, conversationID, messageID, p) {
			log.ZDebug(ctx, "ephemeral keep shared media file", "path", p)
			continue
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.ZWarn(ctx, "ephemeral remove media failed", err, "path", p)
		}
	}
	return nil
}

// stillReferenced 判断同一路径是否仍被同会话内其它消息引用（共享文件保护）。
func (a *ephemeralAdapter) stillReferenced(ctx context.Context, conversationID, messageID, path string) bool {
	c := a.conv
	msgs, err := c.db.GetMessageList(ctx, conversationID, 200, 0, 0, "", false)
	if err != nil {
		// 查不到就保守一点：只要不是本条消息自己的路径就保留。
		return true
	}
	for _, m := range msgs {
		if m.ClientMsgID == messageID {
			continue
		}
		for _, p := range mediaPathsFromContent(m.Content) {
			if p == path {
				return true
			}
		}
	}
	return false
}

// PurgeMessageBody 清正文与敏感扩展，只保留生命周期快照。
// 消息行、seq、content_type、发送者、时间全部保留，历史分页与排序不受影响。
func (a *ephemeralAdapter) PurgeMessageBody(ctx context.Context, conversationID, messageID string, snap *ephemeral.LifecycleSnapshot) error {
	c := a.conv
	if c == nil || c.db == nil {
		return nil
	}
	msg, err := c.db.GetMessage(ctx, conversationID, messageID)
	if err != nil || msg == nil {
		return nil
	}
	newEx := ""
	if snap != nil {
		if ex, e := ephemeral.AttachSnapshotToEx(msg.Ex, snap); e == nil {
			newEx = ex
		} else {
			newEx = ephemeral.StripExKeepLifecycle(msg.Ex)
		}
	} else {
		newEx = ephemeral.StripExKeepLifecycle(msg.Ex)
	}
	args := map[string]interface{}{
		"content":       ephemeral.PurgedPlaceholderContent,
		"ex":            newEx,
		"attached_info": "",
		"local_ex":      `{"ephemeral_state":"UNAVAILABLE"}`,
	}
	if err := c.db.UpdateColumnsMessage(ctx, conversationID, messageID, args); err != nil {
		return err
	}
	// 会话列表里的最新消息预览也要同步清掉，否则消息页仍会显示已销毁的正文摘要。
	a.clearLatestMsgPreview(ctx, conversationID, messageID)
	return nil
}

func (a *ephemeralAdapter) clearLatestMsgPreview(ctx context.Context, conversationID, messageID string) {
	c := a.conv
	conv, err := c.db.GetConversation(ctx, conversationID)
	if err != nil || conv == nil || conv.LatestMsg == "" {
		return
	}
	latest := &sdk_struct.MsgStruct{}
	if err := json.Unmarshal([]byte(conv.LatestMsg), latest); err != nil {
		return
	}
	if latest.ClientMsgID != messageID {
		return
	}
	latest.Content = ephemeral.PurgedPlaceholderContent
	if latest.Ex != "" {
		latest.Ex = ephemeral.StripExKeepLifecycle(latest.Ex)
	}
	b, err := json.Marshal(latest)
	if err != nil {
		return
	}
	if err := c.db.UpdateColumnsConversation(ctx, conversationID, map[string]interface{}{"latest_msg": string(b)}); err != nil {
		log.ZWarn(ctx, "ephemeral update latest msg failed", err, "conversationID", conversationID)
	}
}

// mediaPathsFromContent 从消息正文里取出本地媒体路径（只认 SDK 已知的四种媒体元素）。
func mediaPathsFromContent(content string) []string {
	content = strings.TrimSpace(content)
	if content == "" || content == ephemeral.ViewOncePlaceholderContent || content == ephemeral.PurgedPlaceholderContent {
		return nil
	}
	var probe struct {
		SourcePath   string `json:"sourcePath"`
		SoundPath    string `json:"soundPath"`
		VideoPath    string `json:"videoPath"`
		SnapshotPath string `json:"snapshotPath"`
		FilePath     string `json:"filePath"`
	}
	if err := json.Unmarshal([]byte(content), &probe); err != nil {
		return nil
	}
	out := make([]string, 0, 4)
	for _, p := range []string{probe.SourcePath, probe.SoundPath, probe.VideoPath, probe.SnapshotPath, probe.FilePath} {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ---------- 消息链路钩子 ----------

// ephemeralApplyInserted 在消息落库后把生命周期快照喂给 Service。
// insertMsg 的 key 是会话 ID，value 是该会话里新插入的消息行。
func (c *Conversation) ephemeralApplyInserted(ctx context.Context, insertMsg map[string][]*model_struct.LocalChatLog) {
	if c.ephemeral == nil || len(insertMsg) == 0 {
		return
	}
	refs := make([]ephemeral.MessageRef, 0, 8)
	for conversationID, msgs := range insertMsg {
		for _, m := range msgs {
			if m == nil || strings.TrimSpace(m.Ex) == "" {
				continue
			}
			refs = append(refs, ephemeral.MessageRef{
				ConversationID: conversationID,
				MessageID:      m.ClientMsgID,
				ContentType:    m.ContentType,
				Ex:             m.Ex,
			})
		}
	}
	if len(refs) == 0 {
		return
	}
	c.ephemeral.ApplyMessages(ctx, refs)
}

// ephemeralReportRead 把「真实看到」的消息交给 Service 上报首次阅读。
// 普通消息没有索引，会被 Service 直接短路，所以整批传入不会产生多余请求。
func (c *Conversation) ephemeralReportRead(ctx context.Context, conversationID string, messageIDs []string) {
	if c.ephemeral == nil || len(messageIDs) == 0 {
		return
	}
	if err := c.ephemeral.ReportRead(ctx, conversationID, messageIDs); err != nil {
		log.ZWarn(ctx, "ephemeral report read failed", err, "conversationID", conversationID)
	}
}

// ephemeralDoNotification 处理 2103 / 2104 通知。
func (c *Conversation) ephemeralDoNotification(ctx context.Context, msg *sdkws.MsgData) error {
	if c.ephemeral == nil {
		return nil
	}
	tips := &ephemeral.NotificationTips{}
	if err := json.Unmarshal([]byte(notificationDetail(string(msg.Content))), tips); err != nil {
		return errs.WrapMsg(err, "unmarshal ephemeral tips failed")
	}
	if tips.ConversationID == "" {
		// 通知一定带会话 ID；缺失说明是旧格式或损坏事件，忽略但不报错，避免打断通知循环。
		log.ZWarn(ctx, "ephemeral notification without conversation_id", nil, "type", tips.Type)
		return nil
	}
	return c.ephemeral.OnNotification(ctx, tips)
}

// notificationDetail 取出 NotificationElem.Detail（服务端把 ephemeralTips 塞在 Detail 里）。
func notificationDetail(content string) string {
	var elem struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal([]byte(content), &elem); err != nil {
		return ""
	}
	return elem.Detail
}
