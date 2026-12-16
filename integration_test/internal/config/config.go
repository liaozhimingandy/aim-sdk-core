package config

import (
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-protocol/constant"
)

const (
	TestIP              = "127.0.0.1"
	APIAddr             = "http://" + TestIP + ":10002"
	WsAddr              = "ws://" + TestIP + ":10001"
	AdminUserID         = "imAdmin"
	Secret              = "aim-test-secret"
	PlatformID          = constant.AndroidPlatformID
	LogLevel            = 3
	DataDir             = "./data/"
	LogFilePath         = "./logs/"
	IsLogStandardOutput = false
)

func GetConf() sdk_struct.IMConfig {
	var cf sdk_struct.IMConfig
	cf.ApiAddr = APIAddr
	cf.WsAddr = WsAddr
	cf.DataDir = DataDir
	cf.LogLevel = LogLevel
	cf.IsExternalExtensions = true
	cf.PlatformID = int32(PlatformID)
	cf.LogFilePath = LogFilePath
	cf.IsLogStandardOutput = IsLogStandardOutput
	return cf
}
