//go:build !js

package db

import (
	"context"
	"sort"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"aim/aim-sdk-core/pkg/constant"
	"aim/aim-sdk-core/pkg/db/model_struct"
)

func TestLegacyTableMigrationRenamesAndPreservesData(t *testing.T) {
	conn, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	stmts := []string{
		`CREATE TABLE local_users (user_id TEXT PRIMARY KEY, name TEXT)`,
		`INSERT INTO local_users(user_id, name) VALUES('u_1', 'alice')`,
		`CREATE TABLE local_conversations (conversation_id TEXT PRIMARY KEY, show_name TEXT)`,
		`INSERT INTO local_conversations(conversation_id, show_name) VALUES('si_u_1_u_2', 'bob')`,
		`CREATE TABLE local_friends (owner_user_id TEXT, friend_user_id TEXT, PRIMARY KEY(owner_user_id, friend_user_id))`,
		`INSERT INTO local_friends VALUES('u_1', 'u_2')`,
		`CREATE TABLE local_app_sdk_version (version TEXT PRIMARY KEY)`,
		`INSERT INTO local_app_sdk_version(version) VALUES('26.12.1-beta')`,
		`CREATE TABLE chat_logs_sg_100 (client_msg_id TEXT PRIMARY KEY, content TEXT)`,
		`INSERT INTO chat_logs_sg_100 VALUES('m_1', 'hello')`,
		`CREATE TABLE local_sg_err_chat_logs_sg_100 (client_msg_id TEXT PRIMARY KEY, content TEXT)`,
		`INSERT INTO local_sg_err_chat_logs_sg_100 VALUES('m_err', 'oops')`,
		`CREATE TABLE local_chat_logs (client_msg_id TEXT PRIMARY KEY, content TEXT)`,
		`INSERT INTO local_chat_logs VALUES('m_base', 'base')`,
	}
	for _, s := range stmts {
		if err := conn.Exec(s).Error; err != nil {
			t.Fatalf("setup %q: %v", s, err)
		}
	}
	d := &DataBase{conn: conn}
	if err := d.migrateLegacyTableNames(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// 幂等：再执行一次不应报错或改动数据
	if err := d.migrateLegacyTableNames(context.Background()); err != nil {
		t.Fatalf("migrate second time: %v", err)
	}

	tables, err := d.GetExistTables(context.Background())
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	sort.Strings(tables)
	want := []string{"im_app_sdk_version", "im_conversation", "im_friend", "im_message", "im_message_err_sg_100", "im_message_sg_100", "im_user"}
	if len(tables) != len(want) {
		t.Fatalf("tables = %v, want %v", tables, want)
	}
	for i := range want {
		if tables[i] != want[i] {
			t.Fatalf("tables = %v, want %v", tables, want)
		}
	}

	var name string
	if err := conn.Raw(`SELECT name FROM im_user WHERE user_id='u_1'`).Scan(&name).Error; err != nil || name != "alice" {
		t.Fatalf("im_user data = %q, %v", name, err)
	}
	var content string
	if err := conn.Raw(`SELECT content FROM im_message_sg_100 WHERE client_msg_id='m_1'`).Scan(&content).Error; err != nil || content != "hello" {
		t.Fatalf("im_message_sg_100 data = %q, %v", content, err)
	}
	if err := conn.Raw(`SELECT content FROM im_message_err_sg_100 WHERE client_msg_id='m_err'`).Scan(&content).Error; err != nil || content != "oops" {
		t.Fatalf("im_message_err_sg_100 data = %q, %v", content, err)
	}
	if err := conn.Raw(`SELECT content FROM im_message WHERE client_msg_id='m_base'`).Scan(&content).Error; err != nil || content != "base" {
		t.Fatalf("im_message data = %q, %v", content, err)
	}
}

func TestModelTableNamesAndPrefixes(t *testing.T) {
	names := []string{
		model_struct.LocalFriend{}.TableName(),
		model_struct.LocalFriendRequest{}.TableName(),
		model_struct.LocalGroup{}.TableName(),
		model_struct.LocalGroupMember{}.TableName(),
		model_struct.LocalGroupRequest{}.TableName(),
		model_struct.LocalAdminGroupRequest{}.TableName(),
		model_struct.LocalUser{}.TableName(),
		model_struct.LocalBlack{}.TableName(),
		model_struct.LocalConversation{}.TableName(),
		model_struct.LocalConversationUnreadMessage{}.TableName(),
		model_struct.LocalChatLog{}.TableName(),
		model_struct.LocalChatLogReactionExtensions{}.TableName(),
		model_struct.NotificationSeqs{}.TableName(),
		model_struct.LocalUpload{}.TableName(),
		model_struct.LocalStranger{}.TableName(),
		model_struct.LocalSendingMessages{}.TableName(),
		model_struct.LocalUserCommand{}.TableName(),
		model_struct.LocalVersionSync{}.TableName(),
		model_struct.LocalAppSDKVersion{}.TableName(),
		model_struct.LocalSeq{}.TableName(),
	}
	for _, n := range names {
		if len(n) < 4 || n[:3] != "im_" {
			t.Fatalf("table name %q should start with im_", n)
		}
	}
	if constant.ChatLogsTableNamePre != "im_message_" {
		t.Fatalf("ChatLogsTableNamePre = %q", constant.ChatLogsTableNamePre)
	}
	if constant.SuperGroupErrChatLogsTableNamePre != "im_message_err_" {
		t.Fatalf("SuperGroupErrChatLogsTableNamePre = %q", constant.SuperGroupErrChatLogsTableNamePre)
	}
	if got := constant.ChatLogsTableNamePre + "sg_1"; got != "im_message_sg_1" {
		t.Fatalf("message table = %q", got)
	}
}
