package page

import "github.com/aim-im/aim-protocol/sdkws"

type PageReq interface {
	GetPagination() *sdkws.RequestPagination
}
