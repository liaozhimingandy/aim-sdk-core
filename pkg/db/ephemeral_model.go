//go:build !js
// +build !js

package db

import (
	"context"
	"sync"

	"aim/aim-sdk-core/pkg/ephemeral"
	"github.com/aim-im/aim-tools/errs"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ephemeralSchemaOnce 保证建表只做一次。注意必须按「连接」而不是按「包」维度去重：
// DataBase 会随账号切换重建（每个账号一个本地库文件），如果只用包级 Once，
// 第一个账号建表后 Once 已触发，切到第二个账号时会跳过建表导致缺表。
var (
	ephemeralSchemaMu    sync.Mutex
	ephemeralSchemaOnce  = map[*gorm.DB]*sync.Once{}
	ephemeralSchemaError = map[*gorm.DB]error{}
)

func ephemeralOnceFor(conn *gorm.DB) *sync.Once {
	ephemeralSchemaMu.Lock()
	defer ephemeralSchemaMu.Unlock()
	once, ok := ephemeralSchemaOnce[conn]
	if !ok {
		once = &sync.Once{}
		ephemeralSchemaOnce[conn] = once
	}
	return once
}

const ephemeralLifecycleDDL = `CREATE TABLE IF NOT EXISTS "im_message_lifecycle" (
	"message_id" CHAR(64) PRIMARY KEY,
	"conversation_id" CHAR(128),
	"mode" VARCHAR(32),
	"duration_seconds" INTEGER DEFAULT 0,
	"policy_version" INTEGER DEFAULT 0,
	"view_once" NUMERIC DEFAULT 0,
	"status" VARCHAR(16),
	"expire_at_ms" INTEGER DEFAULT 0,
	"read_at_ms" INTEGER DEFAULT 0,
	"consumed" NUMERIC DEFAULT 0,
	"purged" NUMERIC DEFAULT 0,
	"updated_at_ms" INTEGER DEFAULT 0
)`

const ephemeralDueIndexDDL = `CREATE INDEX IF NOT EXISTS "idx_ephemeral_due" ON "im_message_lifecycle" ("purged", "expire_at_ms")`

const ephemeralConvIndexDDL = `CREATE INDEX IF NOT EXISTS "idx_ephemeral_conv" ON "im_message_lifecycle" ("conversation_id")`

const ephemeralPolicyDDL = `CREATE TABLE IF NOT EXISTS "im_ephemeral_policy" (
	"conversation_id" CHAR(128) PRIMARY KEY,
	"mode" VARCHAR(32),
	"duration_seconds" INTEGER DEFAULT 0,
	"policy_version" INTEGER DEFAULT 0,
	"updated_by" CHAR(64),
	"updated_at_ms" INTEGER DEFAULT 0,
	"server_time_ms" INTEGER DEFAULT 0
)`

func (d *DataBase) ensureEphemeralSchema(ctx context.Context) error {
	if d == nil || d.conn == nil {
		return errs.New("database is not initialized").Wrap()
	}
	var err error
	ephemeralOnceFor(d.conn).Do(func() {
		conn := d.conn.WithContext(ctx)
		for _, stmt := range []string{
			ephemeralLifecycleDDL, ephemeralDueIndexDDL, ephemeralConvIndexDDL, ephemeralPolicyDDL,
		} {
			if e := conn.Exec(stmt).Error; e != nil {
				err = e
				return
			}
		}
		ephemeralSchemaMu.Lock()
		ephemeralSchemaError[d.conn] = err
		ephemeralSchemaMu.Unlock()
	})
	if err != nil {
		return errs.WrapMsg(err, "ensure ephemeral schema failed")
	}
	ephemeralSchemaMu.Lock()
	cached := ephemeralSchemaError[d.conn]
	ephemeralSchemaMu.Unlock()
	if cached != nil {
		return errs.WrapMsg(cached, "ensure ephemeral schema failed")
	}
	return nil
}

// UpsertLifecycle 写入生命周期索引。
//
// 乱序/重复保护在 SQL 层完成，而不是先读后写（避免并发设备事件互相覆盖）：
//   - updated_at_ms 更旧的行不会被覆盖；
//   - purged / consumed 是不可逆状态，只允许从 false 变 true。
func (d *DataBase) UpsertLifecycle(ctx context.Context, rec *ephemeral.Record) error {
	if rec == nil || rec.MessageID == "" {
		return errs.New("message_id is required").Wrap()
	}
	if err := d.ensureEphemeralSchema(ctx); err != nil {
		return err
	}
	d.mRWMutex.Lock()
	defer d.mRWMutex.Unlock()
	return d.conn.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "message_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"conversation_id":  gorm.Expr("excluded.conversation_id"),
			"mode":             gorm.Expr("excluded.mode"),
			"duration_seconds": gorm.Expr("excluded.duration_seconds"),
			"policy_version":   gorm.Expr("excluded.policy_version"),
			"view_once":        gorm.Expr("excluded.view_once"),
			"status":           gorm.Expr("excluded.status"),
			// expire_at 一旦由服务端确定就不再回退成 0。
			"expire_at_ms": gorm.Expr("CASE WHEN excluded.expire_at_ms > 0 THEN excluded.expire_at_ms ELSE im_message_lifecycle.expire_at_ms END"),
			"read_at_ms":   gorm.Expr("CASE WHEN excluded.read_at_ms > 0 THEN excluded.read_at_ms ELSE im_message_lifecycle.read_at_ms END"),
			"consumed":     gorm.Expr("CASE WHEN im_message_lifecycle.consumed = 1 THEN 1 ELSE excluded.consumed END"),
			"purged":       gorm.Expr("CASE WHEN im_message_lifecycle.purged = 1 THEN 1 ELSE excluded.purged END"),
			"updated_at_ms": gorm.Expr("CASE WHEN excluded.updated_at_ms >= im_message_lifecycle.updated_at_ms " +
				"THEN excluded.updated_at_ms ELSE im_message_lifecycle.updated_at_ms END"),
		}),
		// 只有「不比库里旧」的事件才允许覆盖，防止乱序事件把状态打回去。
		Where: clause.Where{Exprs: []clause.Expression{
			gorm.Expr("excluded.updated_at_ms >= im_message_lifecycle.updated_at_ms"),
		}},
	}).Create(rec).Error
}

// GetLifecycle 读取单条消息生命周期；不存在返回 nil, nil。
func (d *DataBase) GetLifecycle(ctx context.Context, messageID string) (*ephemeral.Record, error) {
	if err := d.ensureEphemeralSchema(ctx); err != nil {
		return nil, err
	}
	var rec ephemeral.Record
	t := d.conn.WithContext(ctx).Where("message_id = ?", messageID).Limit(1).Find(&rec)
	if t.Error != nil {
		return nil, errs.WrapMsg(t.Error, "get lifecycle failed")
	}
	if t.RowsAffected == 0 {
		return nil, nil
	}
	return &rec, nil
}

// ListLifecycleByConversation 列出一个会话的生命周期索引（不读消息表，避免全表扫描）。
func (d *DataBase) ListLifecycleByConversation(ctx context.Context, conversationID string) ([]*ephemeral.Record, error) {
	if err := d.ensureEphemeralSchema(ctx); err != nil {
		return nil, err
	}
	var recs []*ephemeral.Record
	t := d.conn.WithContext(ctx).Where("conversation_id = ?", conversationID).
		Order("message_id asc").Find(&recs)
	if t.Error != nil {
		return nil, errs.WrapMsg(t.Error, "list lifecycle by conversation failed")
	}
	return recs, nil
}

// ListDueLifecycles 走 idx_ephemeral_due 部分索引取到期记录，不做全表扫描。
func (d *DataBase) ListDueLifecycles(ctx context.Context, nowMs int64, limit int) ([]*ephemeral.Record, error) {
	if err := d.ensureEphemeralSchema(ctx); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	var recs []*ephemeral.Record
	t := d.conn.WithContext(ctx).
		Where("purged = ? AND expire_at_ms > 0 AND expire_at_ms <= ?", false, nowMs).
		Order("expire_at_ms asc").Limit(limit).Find(&recs)
	if t.Error != nil {
		return nil, errs.WrapMsg(t.Error, "list due lifecycles failed")
	}
	return recs, nil
}

// SavePolicy 缓存会话策略（服务端仍是唯一事实源，这里只用于秒开与断网展示）。
func (d *DataBase) SavePolicy(ctx context.Context, p *ephemeral.PolicyRecord) error {
	if p == nil || p.ConversationID == "" {
		return errs.New("conversation_id is required").Wrap()
	}
	if err := d.ensureEphemeralSchema(ctx); err != nil {
		return err
	}
	d.mRWMutex.Lock()
	defer d.mRWMutex.Unlock()
	// 策略版本只增不减：旧版本事件不能覆盖新版本。
	return d.conn.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "conversation_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"mode":             gorm.Expr("CASE WHEN excluded.policy_version >= im_ephemeral_policy.policy_version THEN excluded.mode ELSE im_ephemeral_policy.mode END"),
			"duration_seconds": gorm.Expr("CASE WHEN excluded.policy_version >= im_ephemeral_policy.policy_version THEN excluded.duration_seconds ELSE im_ephemeral_policy.duration_seconds END"),
			"updated_by":       gorm.Expr("CASE WHEN excluded.policy_version >= im_ephemeral_policy.policy_version THEN excluded.updated_by ELSE im_ephemeral_policy.updated_by END"),
			"updated_at_ms":    gorm.Expr("CASE WHEN excluded.policy_version >= im_ephemeral_policy.policy_version THEN excluded.updated_at_ms ELSE im_ephemeral_policy.updated_at_ms END"),
			"server_time_ms":   gorm.Expr("CASE WHEN excluded.policy_version >= im_ephemeral_policy.policy_version THEN excluded.server_time_ms ELSE im_ephemeral_policy.server_time_ms END"),
			"policy_version":   gorm.Expr("CASE WHEN excluded.policy_version >= im_ephemeral_policy.policy_version THEN excluded.policy_version ELSE im_ephemeral_policy.policy_version END"),
		}),
	}).Create(p).Error
}

// GetPolicy 读取策略缓存；不存在返回 nil, nil。
func (d *DataBase) GetPolicy(ctx context.Context, conversationID string) (*ephemeral.PolicyRecord, error) {
	if err := d.ensureEphemeralSchema(ctx); err != nil {
		return nil, err
	}
	var p ephemeral.PolicyRecord
	t := d.conn.WithContext(ctx).Where("conversation_id = ?", conversationID).Limit(1).Find(&p)
	if t.Error != nil {
		return nil, errs.WrapMsg(t.Error, "get policy failed")
	}
	if t.RowsAffected == 0 {
		return nil, nil
	}
	return &p, nil
}

// 编译期断言：*DataBase 必须实现 SDK 的 Store 接口。
var _ ephemeral.Store = (*DataBase)(nil)
