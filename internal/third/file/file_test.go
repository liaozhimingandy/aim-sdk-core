//go:build integration

package file

import (
	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/sdk_struct"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// 集成测试凭据一律从环境变量读取，仓库里不保存任何真实 Token、地址或账号。
// 需要运行时：
//   AIM_TEST_API_ADDR=... AIM_TEST_USER_ID=... AIM_TEST_USER_TOKEN=... \
//   AIM_TEST_UPLOAD_FILE=... go test -tags integration ./internal/third/file/
func integrationConfig(t *testing.T) *ccontext.GlobalConfig {
	t.Helper()
	addr := os.Getenv("AIM_TEST_API_ADDR")
	userID := os.Getenv("AIM_TEST_USER_ID")
	token := os.Getenv("AIM_TEST_USER_TOKEN")
	if addr == "" || userID == "" || token == "" {
		t.Skip("AIM_TEST_API_ADDR / AIM_TEST_USER_ID / AIM_TEST_USER_TOKEN 未设置，跳过上传集成测试")
	}
	return &ccontext.GlobalConfig{
		UserID: userID,
		Token:  token,
		IMConfig: sdk_struct.IMConfig{
			ApiAddr: addr,
		},
	}
}

func TestUpload(t *testing.T) {
	conf := integrationConfig(t)
	ctx := ccontext.WithInfo(context.WithValue(context.Background(), "operationID", "OP123456"), conf)
	f := NewFile(nil, conf.UserID)

	fp := os.Getenv("AIM_TEST_UPLOAD_FILE")
	if fp == "" {
		t.Skip("AIM_TEST_UPLOAD_FILE 未设置，跳过本地上传集成测试")
	}

	resp, err := f.UploadFile(ctx, &UploadFileReq{
		Filepath: fp,
		Name:     filepath.Base(fp),
		Cause:    "test",
	}, nil)
	if err != nil {
		t.Fatal("failed", err)
	}
	t.Log("success", resp.URL)
}
