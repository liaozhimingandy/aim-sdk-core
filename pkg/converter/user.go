package converter

import (
	"aim/aim-sdk-core/pkg/db/model_struct"
	"aim/aim-sdk-core/sdk_struct"
	"github.com/aim-im/aim-protocol/sdkws"
)

func ServerUserToLocal(info *sdkws.UserInfo) *model_struct.LocalUser {
	if info == nil {
		return nil
	}
	return &model_struct.LocalUser{
		UserID:           info.UserID,
		Nickname:         info.Nickname,
		FaceURL:          info.FaceURL,
		CreateTime:       info.CreateTime,
		Ex:               info.Ex,
		GlobalRecvMsgOpt: info.GlobalRecvMsgOpt,
		UserName:         info.UserName,
	}
}

func LocalUserToPublic(user *model_struct.LocalUser) *sdk_struct.PublicUser {
	if user == nil {
		return nil
	}
	return &sdk_struct.PublicUser{
		UserID:     user.UserID,
		Nickname:   user.Nickname,
		FaceURL:    user.FaceURL,
		Ex:         user.Ex,
		CreateTime: user.CreateTime,
		UserName:   user.UserName,
	}
}
