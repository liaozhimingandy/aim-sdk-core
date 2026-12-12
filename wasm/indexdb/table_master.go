//go:build js && wasm
// +build js,wasm

package indexdb

import (
	"context"

	"github.com/aim-im/aim-core-sdk/v3/pkg/utils"
	"github.com/aim-im/aim-core-sdk/v3/wasm/exec"
)

type LocalTableMaster struct {
}

func NewLocalTableMaster() *LocalTableMaster {
	return &LocalTableMaster{}
}

func (i *LocalTableMaster) GetExistTables(ctx context.Context) (result []string, err error) {
	nameList, err := exec.Exec()
	if err != nil {
		return nil, err
	} else {
		if v, ok := nameList.(string); ok {
			err := utils.JsonStringToStruct(v, &result)
			if err != nil {
				return nil, err
			}
			return result, err
		} else {
			return nil, exec.ErrType
		}
	}
}
