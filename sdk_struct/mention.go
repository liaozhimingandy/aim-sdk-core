package sdk_struct

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"

	"aim/aim-sdk-core/pkg/constant"
)

const (
	MentionTypeUser = "user"
	MentionTypeAll  = "all"
	// MentionAllName is the display text used for @all across platforms.
	MentionAllName = "所有人"
	// MaxMentionCount mirrors CreateTextAtMessage's historical 10-recipient limit.
	MaxMentionCount = 10
)

// MentionElem is one structured @ segment inside AtTextElem.Text.
// Start/Length are measured in UTF-16 code units so Android, iOS and Web agree.
type MentionElem struct {
	Type        string `json:"type"`
	UserID      string `json:"userID,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Start       int32  `json:"start"`
	Length      int32  `json:"length"`
	Order       int32  `json:"order"`
}

// MentionUTF16Length returns the number of UTF-16 code units in s.
func MentionUTF16Length(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// ValidateMentions checks structure, UTF-16 ranges, surrogate boundaries, ordering,
// overlaps, duplicates, the 10 recipient limit, and that every segment equals
// "@" + DisplayName. DisplayName is filled with "所有人" for @all when empty.
func ValidateMentions(text string, mentions []*MentionElem) error {
	if len(mentions) == 0 {
		return errors.New("mentions is required")
	}
	if len(mentions) > MaxMentionCount {
		return fmt.Errorf("mentions exceeds limit of %d", MaxMentionCount)
	}
	units := utf16.Encode([]rune(text))
	seenUsers := make(map[string]struct{}, len(mentions))
	sawAll := false
	prevEnd := int32(-1)
	for i, m := range mentions {
		if m == nil {
			return fmt.Errorf("mentions[%d] is nil", i)
		}
		if m.Order != int32(i) {
			return fmt.Errorf("mentions[%d].order must be %d", i, i)
		}
		if m.Start < 0 || m.Length <= 0 {
			return fmt.Errorf("mentions[%d] has invalid range", i)
		}
		start := int(m.Start)
		end := start + int(m.Length)
		if end > len(units) {
			return fmt.Errorf("mentions[%d] range exceeds text length", i)
		}
		if isUTF16LowSurrogate(units[start]) || (end < len(units) && isUTF16LowSurrogate(units[end])) {
			return fmt.Errorf("mentions[%d] splits a surrogate pair", i)
		}
		if m.Start < prevEnd {
			return fmt.Errorf("mentions[%d] overlaps or is out of order", i)
		}
		prevEnd = int32(end)
		segment := string(utf16.Decode(units[start:end]))
		switch m.Type {
		case MentionTypeAll:
			if sawAll {
				return errors.New("mention all is duplicated")
			}
			if m.UserID != "" && m.UserID != constant.AtAllString {
				return fmt.Errorf("mentions[%d] @all must not carry a userID", i)
			}
			sawAll = true
			if m.DisplayName == "" {
				m.DisplayName = MentionAllName
			}
			if m.DisplayName != MentionAllName {
				return fmt.Errorf("mentions[%d] @all displayName must be %q", i, MentionAllName)
			}
			if segment != "@"+m.DisplayName {
				return fmt.Errorf("mentions[%d] segment does not match displayName", i)
			}
		case MentionTypeUser:
			userID := strings.TrimSpace(m.UserID)
			if userID == "" {
				return fmt.Errorf("mentions[%d] userID is required", i)
			}
			if userID == constant.AtAllString {
				return fmt.Errorf("mentions[%d] user mention must not use AtAllTag", i)
			}
			if _, ok := seenUsers[userID]; ok {
				return fmt.Errorf("mentions[%d] duplicates user %s", i, userID)
			}
			seenUsers[userID] = struct{}{}
			m.UserID = userID
			if strings.TrimSpace(m.DisplayName) == "" {
				return fmt.Errorf("mentions[%d] displayName is required", i)
			}
			if segment != "@"+m.DisplayName {
				return fmt.Errorf("mentions[%d] segment does not match displayName", i)
			}
		default:
			return fmt.Errorf("mentions[%d] has unsupported type %q", i, m.Type)
		}
	}
	return nil
}

// BuildAtFields derives the legacy atUserList / atUsersInfo fields from structured mentions.
func BuildAtFields(mentions []*MentionElem) ([]string, []*AtInfo) {
	userList := make([]string, 0, len(mentions))
	usersInfo := make([]*AtInfo, 0, len(mentions))
	for _, m := range mentions {
		if m == nil {
			continue
		}
		if m.Type == MentionTypeAll {
			userList = append(userList, constant.AtAllString)
			usersInfo = append(usersInfo, &AtInfo{AtUserID: constant.AtAllString, GroupNickname: MentionAllName})
			continue
		}
		userList = append(userList, m.UserID)
		usersInfo = append(usersInfo, &AtInfo{AtUserID: m.UserID, GroupNickname: m.DisplayName})
	}
	return userList, usersInfo
}

func isUTF16LowSurrogate(u uint16) bool { return u >= 0xDC00 && u <= 0xDFFF }
