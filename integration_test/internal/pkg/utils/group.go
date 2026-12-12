package utils

import "github.com/aim-im/aim-core-sdk/v3/integration_test/internal/vars"

func BuildGroupName(ownerID, type_ string) string {
	return vars.GroupNamePrefix + type_ + "_" + ownerID
}
