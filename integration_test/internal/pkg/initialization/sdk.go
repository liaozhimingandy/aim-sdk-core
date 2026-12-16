package initialization

import (
	"aim/aim-sdk-core/integration_test/internal/manager"
)

func GenUserIDs() {
	manager.NewUserManager(manager.NewMetaManager()).GenAllUserIDs()
}
