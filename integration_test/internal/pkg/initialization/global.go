package initialization

import (
	"context"
	"aim/aim-sdk-core/integration_test/internal/config"
	"aim/aim-sdk-core/integration_test/internal/sdk"
	"aim/aim-sdk-core/integration_test/internal/vars"
	"math"
	"math/rand"
	"time"
)

func InitGlobalData() {
	sdk.TestSDKs = make([]*sdk.TestSDK, vars.UserNum)
	vars.Contexts = make([]context.Context, vars.UserNum)
	vars.Cancels = make([]context.CancelFunc, vars.UserNum)
	vars.LoginUserNum = int(math.Floor(vars.LoginRate * float64(vars.UserNum)))
	vars.RecvMsgConsuming = make(chan *vars.StatMsg, config.MaxCheckMsg)
	rand.New(rand.NewSource(time.Now().UnixNano()))
}
