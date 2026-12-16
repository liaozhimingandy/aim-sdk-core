package initialization

import (
	"fmt"

	"aim/aim-sdk-core/sdk_struct"
	"aim/aim-sdk-core/version"
	"github.com/aim-im/aim-protocol/constant"
	"github.com/aim-im/aim-tools/log"
)

const (
	rotateCount  uint = 1
	rotationTime uint = 24
)

func InitLog(cf sdk_struct.IMConfig) error {
	if err := log.InitLoggerFromConfig("aim-sdk-core", "", cf.SystemType, constant.PlatformID2Name[int(cf.PlatformID)], int(cf.LogLevel), cf.IsLogStandardOutput, false, cf.LogFilePath, rotateCount, rotationTime, version.Version, true); err != nil {
		fmt.Println("log init failed ", err.Error())
		return err
	}
	return nil
}
