package msgtest

import (
	"fmt"
	"os"

	"github.com/openimsdk/openim-sdk-core/v3/sdk_struct"
	"github.com/openimsdk/protocol/constant"
)

// config here

// system
// 测试环境参数支持环境变量覆盖，默认值对齐本地 AIM 部署。
var (
	TESTIP        = envOr("AIM_TEST_HOST", "127.0.0.1")
	APIADDR       = fmt.Sprintf("http://%v:10002", TESTIP)
	WSADDR        = fmt.Sprintf("ws://%v:10001", TESTIP)
	SECRET        = envOr("AIM_TEST_SECRET", "openIM123")
	MANAGERUSERID = envOr("AIM_TEST_ADMIN_USER", "imAdmin")

	PLATFORMID = constant.WindowsPlatformID
	LogLevel   = uint32(5)
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func GetConfig() *sdk_struct.IMConfig {
	var cf sdk_struct.IMConfig
	cf.ApiAddr = APIADDR
	cf.PlatformID = int32(PLATFORMID)
	cf.WsAddr = WSADDR
	cf.DataDir = "./"
	cf.LogLevel = LogLevel
	cf.IsExternalExtensions = true
	cf.IsLogStandardOutput = true
	cf.LogFilePath = ""
	return &cf

}
