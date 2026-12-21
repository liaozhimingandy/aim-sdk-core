//go:build !js
// +build !js

package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/aim-im/aim-tools/errs"
)

// legacyTableRenames maps SDK Core SQLite table names created by older SDK
// versions (plural / local_ prefix) to the current singular, server-aligned
// names. Existing data is kept in place through ALTER TABLE ... RENAME TO.
var legacyTableRenames = map[string]string{
	"local_friends":                      "im_friend",
	"local_friend_requests":              "im_friend_request",
	"local_groups":                       "im_group",
	"local_group_members":                "im_group_member",
	"local_group_requests":               "im_group_request",
	"local_admin_group_requests":         "im_admin_group_request",
	"local_users":                        "im_user",
	"local_blacks":                       "im_blacklist",
	"local_conversations":                "im_conversation",
	"local_conversation_unread_messages": "im_conversation_unread_message",
	"local_notification_seqs":            "im_notification_seq",
	"local_uploads":                      "im_upload",
	"local_stranger":                     "im_stranger",
	"local_sending_messages":             "im_sending_message",
	"local_user_command":                 "im_user_command",
	"local_sync_version":                 "im_sync_version",
	"local_app_sdk_version":              "im_app_sdk_version",
	"local_seq_data":                     "im_seq_data",
	"local_seqs":                         "im_seq",
	"local_chat_logs":                    "im_message",
	"local_chat_log_reaction_extensions": "im_message_reaction_extension",
}

// Per-conversation message tables use a prefix + conversationID suffix.
const (
	legacyChatLogsTablePrefix         = "chat_logs_"
	chatLogsTablePrefix               = "im_message_"
	legacySuperGroupErrChatLogsPrefix = "local_sg_err_chat_logs_"
	superGroupErrChatLogsPrefix       = "im_message_err_"
)

// migrateLegacyTableNames renames old SDK Core SQLite tables to the current
// singular im_* naming. It is idempotent, only touches known legacy table
// names and preserves all rows, primary keys and indexes.
func (d *DataBase) migrateLegacyTableNames(ctx context.Context) error {
	var tables []string
	if err := d.conn.WithContext(ctx).Raw("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&tables).Error; err != nil {
		return errs.WrapMsg(err, "list sqlite tables failed")
	}
	existing := make(map[string]struct{}, len(tables))
	for _, t := range tables {
		existing[t] = struct{}{}
	}
	for _, oldName := range tables {
		var newName string
		switch {
		case legacyTableRenames[oldName] != "":
			newName = legacyTableRenames[oldName]
		case strings.HasPrefix(oldName, legacySuperGroupErrChatLogsPrefix):
			newName = superGroupErrChatLogsPrefix + strings.TrimPrefix(oldName, legacySuperGroupErrChatLogsPrefix)
		case strings.HasPrefix(oldName, legacyChatLogsTablePrefix):
			newName = chatLogsTablePrefix + strings.TrimPrefix(oldName, legacyChatLogsTablePrefix)
		default:
			continue
		}
		if newName == "" || newName == oldName {
			continue
		}
		if _, ok := existing[newName]; ok {
			// 目标表已存在（例如之前已迁移过）：跳过，避免覆盖已有数据。
			continue
		}
		stmt := fmt.Sprintf("ALTER TABLE %s RENAME TO %s", quoteSQLiteIdent(oldName), quoteSQLiteIdent(newName))
		if err := d.conn.WithContext(ctx).Exec(stmt).Error; err != nil {
			return errs.WrapMsg(err, fmt.Sprintf("rename sqlite table %s -> %s failed", oldName, newName))
		}
		existing[newName] = struct{}{}
		delete(existing, oldName)
	}
	return nil
}

func quoteSQLiteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
