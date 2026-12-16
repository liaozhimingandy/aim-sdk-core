package unified

import (
	"time"

	"aim/aim-sdk-core/rtc"
)

// CallDTO 是 1:1 通话的跨平台快照。字段名固定，所有语言使用同一形状。
type CallDTO struct {
	CallID       string    `json:"callID"`
	RoomName     string    `json:"roomName"`
	CallType     int16     `json:"callType"`
	CallerID     string    `json:"callerID"`
	CalleeID     string    `json:"calleeID"`
	State        int16     `json:"state"`
	StateName    string    `json:"stateName"`
	Terminal     bool      `json:"terminal"`
	EndReason    string    `json:"endReason,omitempty"`
	CreateTime   int64     `json:"createTime"`
	AnsweredTime int64     `json:"answeredTime"`
	EndTime      int64     `json:"endTime"`
	Participants []PartDTO `json:"participants"`
}

// PartDTO 是通话参与者（媒体层视角）。
type PartDTO struct {
	UserID   string `json:"userID"`
	Identity string `json:"identity"`
	DeviceID string `json:"deviceID"`
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func callDTO(s *rtc.Snapshot) *CallDTO {
	if s == nil {
		return nil
	}
	out := &CallDTO{
		CallID:       s.CallID,
		RoomName:     s.RoomName,
		CallType:     int16(s.Type),
		CallerID:     s.CallerID,
		CalleeID:     s.CalleeID,
		State:        int16(s.State),
		StateName:    s.State.String(),
		Terminal:     s.State.IsTerminalState(),
		EndReason:    s.EndReason,
		CreateTime:   ms(s.CreateTime),
		AnsweredTime: ms(s.AnsweredTime),
		EndTime:      ms(s.EndTime),
		Participants: make([]PartDTO, 0, len(s.Participants)),
	}
	for _, p := range s.Participants {
		out.Participants = append(out.Participants, PartDTO{UserID: p.UserID, Identity: p.Identity, DeviceID: p.DeviceID})
	}
	return out
}

// GroupCallDTO 是群通话的跨平台快照。四类状态分开存放，与 Go Core 语义一致。
type GroupCallDTO struct {
	CallID      string `json:"callID"`
	GroupID     string `json:"groupID"`
	RoomName    string `json:"roomName"`
	CallType    int16  `json:"callType"`
	InitiatorID string `json:"initiatorID"`

	BusinessState        int16  `json:"businessState"`
	BusinessStateName    string `json:"businessStateName"`
	EndReason            string `json:"endReason,omitempty"`
	MaxParticipants      int    `json:"maxParticipants"`
	OccupiedParticipants int    `json:"occupiedParticipants"`
	CreatedAt            int64  `json:"createdAt"`
	StartedAt            int64  `json:"startedAt"`
	EndedAt              int64  `json:"endedAt"`

	SelfState     int16  `json:"selfState"`
	SelfStateName string `json:"selfStateName"`
	SelfDeviceID  string `json:"selfDeviceID"`
	SelfIdentity  string `json:"selfIdentity"`

	MediaState          string `json:"mediaState"`
	LocalAudioEnabled   bool   `json:"localAudioEnabled"`
	LocalVideoEnabled   bool   `json:"localVideoEnabled"`
	LocalSpeakerEnabled bool   `json:"localSpeakerEnabled"`

	Participants []GroupPartDTO `json:"participants"`
}

// GroupPartDTO 是群通话占名额成员。
type GroupPartDTO struct {
	UserID    string `json:"userID"`
	DeviceID  string `json:"deviceID"`
	Identity  string `json:"identity"`
	State     int16  `json:"state"`
	StateName string `json:"stateName"`
	JoinedAt  int64  `json:"joinedAt"`
	LeftAt    int64  `json:"leftAt"`
	IsLocal   bool   `json:"isLocal"`
}

func groupDTO(s *rtc.GroupCallSnapshot) *GroupCallDTO {
	if s == nil {
		return nil
	}
	out := &GroupCallDTO{
		CallID:               s.CallID,
		GroupID:              s.GroupID,
		RoomName:             s.RoomName,
		CallType:             int16(s.CallType),
		InitiatorID:          s.InitiatorID,
		BusinessState:        int16(s.BusinessState),
		BusinessStateName:    s.BusinessState.String(),
		EndReason:            s.EndReason,
		MaxParticipants:      s.MaxParticipants,
		OccupiedParticipants: s.OccupiedParticipants,
		CreatedAt:            ms(s.CreatedAt),
		StartedAt:            ms(s.StartedAt),
		EndedAt:              ms(s.EndedAt),
		SelfState:            int16(s.SelfState),
		SelfStateName:        s.SelfState.String(),
		SelfDeviceID:         s.SelfDeviceID,
		SelfIdentity:         s.SelfIdentity,
		MediaState:           string(s.MediaState),
		LocalAudioEnabled:    s.LocalAudioEnabled,
		LocalVideoEnabled:    s.LocalVideoEnabled,
		LocalSpeakerEnabled:  s.LocalSpeakerEnabled,
		Participants:         make([]GroupPartDTO, 0, len(s.Participants)),
	}
	for _, p := range s.Participants {
		out.Participants = append(out.Participants, GroupPartDTO{
			UserID:    p.UserID,
			DeviceID:  p.DeviceID,
			Identity:  p.Identity,
			State:     int16(p.State),
			StateName: p.State.String(),
			JoinedAt:  ms(p.JoinedAt),
			LeftAt:    ms(p.LeftAt),
			IsLocal:   p.IsLocal,
		})
	}
	return out
}
