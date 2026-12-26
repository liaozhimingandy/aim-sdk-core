package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/pkg/ephemeral"
	"aim/aim-sdk-core/sdk_struct"
)

// OutgoingMessageType selects the concrete SDK message builder.
type OutgoingMessageType string

const (
	OutgoingText     OutgoingMessageType = "text"
	OutgoingImage    OutgoingMessageType = "image"
	OutgoingVideo    OutgoingMessageType = "video"
	OutgoingSound    OutgoingMessageType = "sound"
	OutgoingFile     OutgoingMessageType = "file"
	OutgoingLocation OutgoingMessageType = "location"
	OutgoingQuote    OutgoingMessageType = "quote"
	OutgoingAtText   OutgoingMessageType = "atText"
	OutgoingCustom   OutgoingMessageType = "custom"
	OutgoingSticker  OutgoingMessageType = "sticker"
)

// OutgoingMention is one structured @ segment in an OutgoingMessageDraft.
// Start/Length use UTF-16 code units (same as sdk_struct.MentionElem).
type OutgoingMention struct {
	Type        string `json:"type"`
	UserID      string `json:"userID,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Start       int32  `json:"start"`
	Length      int32  `json:"length"`
	Order       int32  `json:"order"`
}

// OutgoingMessageDraft is the typed message input accepted by SendMessageDraft.
// ClientMsgID is assigned by the SDK builder exactly once; callers never provide it.
type OutgoingMessageDraft struct {
	Type         OutgoingMessageType `json:"type"`
	Text         string              `json:"text,omitempty"`
	Path         string              `json:"path,omitempty"`
	FileName     string              `json:"fileName,omitempty"`
	Duration     int64               `json:"duration,omitempty"`
	VideoType    string              `json:"videoType,omitempty"`
	SnapshotPath string              `json:"snapshotPath,omitempty"`
	Description  string              `json:"description,omitempty"`
	Longitude    float64             `json:"longitude,omitempty"`
	Latitude     float64             `json:"latitude,omitempty"`
	// QuoteMessage is the JSON object of the message being quoted.
	QuoteMessage json.RawMessage `json:"quoteMessage,omitempty"`
	// Mentions is required for OutgoingAtText and rejected for other types.
	Mentions []OutgoingMention `json:"mentions,omitempty"`
	// CustomData / CustomExtension / CustomDescription are used by OutgoingCustom.
	CustomData        string `json:"customData,omitempty"`
	CustomExtension   string `json:"customExtension,omitempty"`
	CustomDescription string `json:"customDescription,omitempty"`
	// Sticker is required for OutgoingSticker and serialized into CustomElem.Data.
	Sticker *sdk_struct.StickerPayload `json:"sticker,omitempty"`
	// Location metadata used by OutgoingLocation. All optional; coordinateSystem
	// defaults to WGS84 because Android/iOS location APIs report WGS84 fixes.
	LocationName       string  `json:"locationName,omitempty"`
	LocationAddress    string  `json:"locationAddress,omitempty"`
	CoordinateSystem   string  `json:"coordinateSystem,omitempty"`
	HorizontalAccuracy float64 `json:"horizontalAccuracy,omitempty"`
	LocationType       string  `json:"locationType,omitempty"`

	// Lifecycle 表达「这条消息阅后即焚 / 一次性查看」的发送意图。
	// 只有意图，最终 expire_at 由服务端确认（客户端无法、也不允许指定过期时间）。
	Lifecycle *EphemeralSendOption `json:"lifecycle,omitempty"`
}

// EphemeralSendOption 是发送侧的生命周期选项。
//
// Mode: none（等同普通消息）/ after_send / after_read / view_once。
// DurationSeconds 必须命中服务端白名单：
//   - after_send: 86400 / 604800 / 2592000
//   - after_read: 5 / 30 / 60 / 300
//   - view_once: 忽略（一次性查看没有倒计时），且只支持图片/视频/语音/文件
type EphemeralSendOption struct {
	Mode            string `json:"mode"`
	DurationSeconds int32  `json:"durationSeconds,omitempty"`
}

// ErrUnsupportedMessageType is returned when an injected runtime cannot build a draft type.
var ErrUnsupportedMessageType = errors.New("aim client: unsupported outgoing message type")

// normalizeCoordinateSystem canonicalizes the coordinate system tag. An empty value
// means "not specified" and defaults to WGS84 (what Android/iOS location APIs report).
// Unknown values return "" so the caller can reject them instead of guessing.
func normalizeCoordinateSystem(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "WGS84", "WGS-84":
		return "WGS84"
	case "GCJ02", "GCJ-02":
		return "GCJ02"
	case "BD09", "BD-09", "BD09LL":
		return "BD09"
	default:
		return ""
	}
}

type messageDraftCreator interface {
	CreateMessage(ctx context.Context, draft OutgoingMessageDraft) (string, error)
}

// SendMessageDraft builds a typed message (single or group) and sends it.
// recvID and groupID are mutually exclusive; groupID selects group chat.
func (i *IM) SendMessageDraft(ctx context.Context, draft OutgoingMessageDraft, recvID, groupID string) (string, error) {
	if err := i.ensure(); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", core.IsContextError(ctx, err)
	}
	recvID = strings.TrimSpace(recvID)
	groupID = strings.TrimSpace(groupID)
	if recvID == "" && groupID == "" {
		return "", core.NewError(core.KindInvalidArgument, 0, i.c.opID, "recvID or groupID is required", nil)
	}
	if recvID != "" && groupID != "" {
		return "", core.NewError(core.KindInvalidArgument, 0, i.c.opID, "recvID and groupID are mutually exclusive", nil)
	}
	if draft.Type == "" {
		draft.Type = OutgoingText
	}
	var messageJSON string
	if creator, ok := i.c.imRuntime.(messageDraftCreator); ok {
		raw, err := creator.CreateMessage(ctx, draft)
		if err != nil {
			return "", err
		}
		messageJSON = raw
	} else {
		if draft.Type != OutgoingText {
			return "", fmt.Errorf("%w: %s", ErrUnsupportedMessageType, draft.Type)
		}
		raw, err := i.c.imRuntime.CreateTextMessage(ctx, draft.Text)
		if err != nil {
			return "", err
		}
		messageJSON = raw
	}
	return i.SendMessage(ctx, messageJSON, recvID, groupID)
}

// CreateMessage builds a typed message via the generation handler and returns its JSON.
func (r *legacyIMRuntime) CreateMessage(ctx context.Context, draft OutgoingMessageDraft) (string, error) {
	mgr, opCtx, cancel, err := r.conversationWith(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()
	conv := mgr.Conversation()
	var msg *sdk_struct.MsgStruct
	switch draft.Type {
	case OutgoingText:
		if strings.TrimSpace(draft.Text) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "text is required", nil)
		}
		msg, err = conv.CreateTextMessage(opCtx, draft.Text)
	case OutgoingImage:
		if strings.TrimSpace(draft.Path) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "path is required for image", nil)
		}
		msg, err = conv.CreateImageMessageFromFullPath(opCtx, draft.Path)
	case OutgoingVideo:
		if strings.TrimSpace(draft.Path) == "" || strings.TrimSpace(draft.SnapshotPath) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "path and snapshotPath are required for video", nil)
		}
		msg, err = conv.CreateVideoMessageFromFullPath(opCtx, draft.Path, draft.VideoType, draft.Duration, draft.SnapshotPath)
	case OutgoingSound:
		if strings.TrimSpace(draft.Path) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "path is required for sound", nil)
		}
		msg, err = conv.CreateSoundMessageFromFullPath(opCtx, draft.Path, draft.Duration)
	case OutgoingFile:
		if strings.TrimSpace(draft.Path) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "path is required for file", nil)
		}
		name := draft.FileName
		if name == "" {
			name = draft.Path
		}
		msg, err = conv.CreateFileMessageFromFullPath(opCtx, draft.Path, name)
	case OutgoingLocation:
		if draft.Latitude < -90 || draft.Latitude > 90 || draft.Longitude < -180 || draft.Longitude > 180 {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "location out of range", nil)
		}
		coord := normalizeCoordinateSystem(draft.CoordinateSystem)
		if coord == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "unsupported coordinateSystem", nil)
		}
		msg, err = conv.CreateLocationMessage(opCtx, draft.Description, draft.Longitude, draft.Latitude)
		if err == nil && msg != nil && msg.LocationElem != nil {
			// Metadata rides on the existing location element; the base three fields
			// keep the exact same meaning so old clients keep rendering correctly.
			msg.LocationElem.Name = strings.TrimSpace(draft.LocationName)
			msg.LocationElem.Address = strings.TrimSpace(draft.LocationAddress)
			msg.LocationElem.CoordinateSystem = coord
			if draft.HorizontalAccuracy > 0 {
				msg.LocationElem.HorizontalAccuracy = draft.HorizontalAccuracy
			}
			if lt := strings.TrimSpace(draft.LocationType); lt != "" && lt != "static" && lt != "live" {
				return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "locationType must be static or live", nil)
			} else if lt != "" {
				msg.LocationElem.LocationType = lt
			}
		}
	case OutgoingQuote:
		if strings.TrimSpace(draft.Text) == "" || len(draft.QuoteMessage) == 0 {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "text and quoteMessage are required for quote", nil)
		}
		var quoted sdk_struct.MsgStruct
		if e := json.Unmarshal(draft.QuoteMessage, &quoted); e != nil {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "quoteMessage is not valid message JSON", e)
		}
		msg, err = conv.CreateQuoteMessage(opCtx, draft.Text, &quoted)
	case OutgoingAtText:
		if strings.TrimSpace(draft.Text) == "" || len(draft.Mentions) == 0 {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "text and mentions are required for atText", nil)
		}
		mentions := make([]*sdk_struct.MentionElem, 0, len(draft.Mentions))
		for _, m := range draft.Mentions {
			mentions = append(mentions, &sdk_struct.MentionElem{
				Type:        m.Type,
				UserID:      m.UserID,
				DisplayName: m.DisplayName,
				Start:       m.Start,
				Length:      m.Length,
				Order:       m.Order,
			})
		}
		var quoted *sdk_struct.MsgStruct
		if len(draft.QuoteMessage) > 0 {
			var q sdk_struct.MsgStruct
			if e := json.Unmarshal(draft.QuoteMessage, &q); e != nil {
				return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "quoteMessage is not valid message JSON", e)
			}
			quoted = &q
		}
		msg, err = conv.CreateTextAtMessageWithMentions(opCtx, draft.Text, mentions, quoted)
	case OutgoingCustom:
		if strings.TrimSpace(draft.CustomData) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "customData is required for custom", nil)
		}
		if !json.Valid([]byte(draft.CustomData)) {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "customData must be valid JSON", nil)
		}
		desc := draft.CustomDescription
		if desc == "" {
			desc = "[自定义消息]"
		}
		msg, err = conv.CreateCustomMessage(opCtx, draft.CustomData, draft.CustomExtension, desc)
	case OutgoingSticker:
		if draft.Sticker == nil {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "sticker payload is required", nil)
		}
		payload := *draft.Sticker
		if payload.CustomType == "" {
			payload.CustomType = sdk_struct.StickerCustomType
		}
		if payload.CustomType != sdk_struct.StickerCustomType || strings.TrimSpace(payload.AssetID) == "" {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "sticker requires customType=sticker and assetID", nil)
		}
		if payload.Schema == 0 {
			payload.Schema = sdk_struct.StickerSchemaVersion
		}
		// New messages never persist temporary URLs; assetID is the stable reference.
		payload.URL = ""
		raw, e := json.Marshal(payload)
		if e != nil {
			return "", e
		}
		msg, err = conv.CreateCustomMessage(opCtx, string(raw), sdk_struct.StickerCustomExt, sdk_struct.StickerDescription)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedMessageType, draft.Type)
	}
	if err != nil {
		return "", mapLegacyError(err)
	}
	if err := applyLifecycleOption(msg, draft.Lifecycle); err != nil {
		return "", err
	}
	return marshalLegacyJSON(msg)
}

// applyLifecycleOption 把发送意图写进消息 ex.lifecycle_request。
// 这里只做本地白名单与内容类型校验，服务端仍会再校验一次并用权威快照覆盖。
func applyLifecycleOption(msg *sdk_struct.MsgStruct, opt *EphemeralSendOption) error {
	if opt == nil {
		return nil
	}
	req, err := ephemeral.SendRequest{Mode: opt.Mode, DurationSeconds: opt.DurationSeconds}.Normalize()
	if err != nil {
		return core.NewError(core.KindInvalidArgument, 0, "", err.Error(), nil)
	}
	if req.Mode == ephemeral.ModeNone {
		return nil
	}
	if req.Mode == ephemeral.ModeViewOnce && !viewOnceSupported(msg.ContentType) {
		return core.NewError(core.KindInvalidArgument, 0, "",
			"view_once only supports image/video/sound/file messages", nil)
	}
	newEx, err := ephemeral.MergeSendRequestIntoEx(msg.Ex, req)
	if err != nil {
		return core.NewError(core.KindStorage, 0, "", "merge lifecycle request failed", err)
	}
	msg.Ex = newEx
	return nil
}

func viewOnceSupported(contentType int32) bool {
	switch contentType {
	case constant.Picture, constant.Video, constant.Sound, constant.File:
		return true
	}
	return false
}

var _ aim_sdk_callback.SendMsgCallBack = (*sendResultCallback)(nil)
