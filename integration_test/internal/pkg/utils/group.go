package utils

import "aim/aim-sdk-core/integration_test/internal/vars"

func BuildGroupName(ownerID, type_ string) string {
	return vars.GroupNamePrefix + type_ + "_" + ownerID
}
