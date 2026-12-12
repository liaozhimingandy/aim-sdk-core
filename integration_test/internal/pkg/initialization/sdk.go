package initialization

import (
	"github.com/aim-im/aim-core-sdk/v3/integration_test/internal/manager"
)

func GenUserIDs() {
	manager.NewUserManager(manager.NewMetaManager()).GenAllUserIDs()
}
