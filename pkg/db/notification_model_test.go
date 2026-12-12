//go:build cgo

package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/aim-im/aim-core-sdk/v3/pkg/db/model_struct"
)

func Test_BatchInsertNotificationSeq(t *testing.T) {
	ctx := context.Background()
	db, err := NewDataBase(ctx, "1695766238", "./", 6)
	if err != nil {
		return
	}
	// log.ZError(ctx, "DB err test", nil, "key", "vale")
	suffix := time.Now().UnixNano()
	notificationSeqs := []*model_struct.NotificationSeqs{
		{
			ConversationID: fmt.Sprintf("n_2882899447_%d_a", suffix),
			Seq:            2,
		},
		{
			ConversationID: fmt.Sprintf("n_2882899447_%d_b", suffix),
			Seq:            3,
		},
	}
	err = db.BatchInsertNotificationSeq(ctx, notificationSeqs)
	if err != nil {
		t.Fatal(err)
	}

}
