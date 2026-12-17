package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/core"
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
)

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
}

// ErrUnsupportedMessageType is returned when an injected runtime cannot build a draft type.
var ErrUnsupportedMessageType = errors.New("aim client: unsupported outgoing message type")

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
		if name == "" { name = draft.Path }
		msg, err = conv.CreateFileMessageFromFullPath(opCtx, draft.Path, name)
	case OutgoingLocation:
		msg, err = conv.CreateLocationMessage(opCtx, draft.Description, draft.Longitude, draft.Latitude)
	case OutgoingQuote:
		if strings.TrimSpace(draft.Text) == "" || len(draft.QuoteMessage) == 0 {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "text and quoteMessage are required for quote", nil)
		}
		var quoted sdk_struct.MsgStruct
		if e := json.Unmarshal(draft.QuoteMessage, &quoted); e != nil {
			return "", core.NewError(core.KindInvalidArgument, 0, r.opID, "quoteMessage is not valid message JSON", e)
		}
		msg, err = conv.CreateQuoteMessage(opCtx, draft.Text, &quoted)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedMessageType, draft.Type)
	}
	if err != nil {
		return "", mapLegacyError(err)
	}
	return marshalLegacyJSON(msg)
}

var _ aim_sdk_callback.SendMsgCallBack = (*sendResultCallback)(nil)
