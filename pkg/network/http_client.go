// Copyright © 2023 OpenIM SDK. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package network

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"aim/aim-sdk-core/pkg/ccontext"
	"aim/aim-sdk-core/pkg/page"
	"aim/aim-sdk-core/pkg/sdkerrs"
	"aim/aim-sdk-core/transport"
	"github.com/aim-im/aim-tools/errs"

	"github.com/aim-im/aim-protocol/sdkws"
	"github.com/aim-im/aim-tools/log"
)

// apiClient is a global HTTP client tuned for weak networks. The total request
// budget stays at 10s; connection setup and TLS handshake get their own shorter
// budgets so a broken network cannot consume the whole request budget before the
// first byte is sent.
var apiClient = newAPIClient()

// tlsClients caches one HTTP client per supplied CA bundle. Empty PEM keeps apiClient.
var (
	tlsClientsMu sync.RWMutex
	tlsClients   = map[string]*http.Client{}
)

func apiClientFor(ctx context.Context) *http.Client {
	conf, ok := ctx.Value(ccontext.GlobalConfigKey{}).(*ccontext.GlobalConfig)
	if !ok || conf == nil || strings.TrimSpace(conf.TLSCAPem) == "" {
		return apiClient
	}
	pem := strings.TrimSpace(conf.TLSCAPem)
	tlsClientsMu.RLock()
	cli, ok := tlsClients[pem]
	tlsClientsMu.RUnlock()
	if ok {
		return cli
	}
	built := transport.NewStdHTTPClient(transport.StdOptions{
		Timeout:               10 * time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		TLSCAPem:              pem,
	})
	tlsClientsMu.Lock()
	if existing, exists := tlsClients[pem]; exists {
		cli = existing
	} else {
		tlsClients[pem] = built
		cli = built
	}
	tlsClientsMu.Unlock()
	return cli
}

func newAPIClient() *http.Client {
	return transport.NewStdHTTPClient(transport.StdOptions{
		Timeout:               10 * time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	})
}

// ApiResponse represents the standard structure of an API response.
type ApiResponse struct {
	ErrCode int             `json:"errCode"`
	ErrMsg  string          `json:"errMsg"`
	ErrDlt  string          `json:"errDlt"`
	Data    json.RawMessage `json:"data"`
}

// ApiPost performs an HTTP POST request to a specified API endpoint.
// It serializes the request object, sends it to the API, and unmarshals the response into the resp object.
// It handles logging, error wrapping, and operation ID validation.
// Context (ctx) is used for passing metadata and control information.
// api: the API endpoint to which the request is sent.
// req: the request object to be sent to the API.
// resp: a pointer to the response object where the API response will be unmarshalled.
// Returns an error if the request fails at any stage.
func ApiPost(ctx context.Context, api string, req, resp any) error {
	return doApiRequest(ctx, http.MethodPost, api, req, resp)
}

// ApiGet performs an HTTP GET request using the same HTTP client, auth headers,
// response envelope parsing and error/logging pipeline as ApiPost.
func ApiGet(ctx context.Context, api string, resp any) error {
	return doApiRequest(ctx, http.MethodGet, api, nil, resp)
}

// bearerKey 标记「这次请求需要 Authorization: Bearer <token>」。
//
// 背景：IM 网关只认 `token` 头，而 AIM Server 的 /auth 系列（设备、设置、扫码）
// 由 authn.requireAIM 校验，只认 `Authorization: Bearer`。两者不能统一成一种头，
// 也不能给所有请求都加 Bearer（会让 IM 网关的日志里出现两份凭据），
// 于是用 ctx 显式声明这一次调用属于账户中心。
type bearerKey struct{}

// WithBearer 返回一个会让后续 API 调用额外携带 Authorization: Bearer 的 ctx。
func WithBearer(ctx context.Context) context.Context {
	return context.WithValue(ctx, bearerKey{}, true)
}

func wantsBearer(ctx context.Context) bool {
	v, _ := ctx.Value(bearerKey{}).(bool)
	return v
}

// noSessionInvalidKey 标记「这次请求的鉴权失败不代表 IM 登录态失效」。
//
// 背景：doApiRequest 对任何非 0 errCode 都会回调 apiErrCallback.OnError，
// 而 1502/1501 会直接触发 SDK 自动 logout 并关闭本地 SQLite（消息页表现为
// “database is closed / 登录态失效”）。账户中心（/auth/*）用的是另一套
// AIM Authn 凭据：在用 IM Token 登录的会话里，这些接口必然返回 1502，
// 若不屏蔽就会把好好的 IM 会话踢下线。所以只对账户中心显式关掉这条联动。
type noSessionInvalidKey struct{}

// WithoutSessionInvalidLogout 返回一个不会因鉴权失败触发 SDK 自动登出的 ctx。
func WithoutSessionInvalidLogout(ctx context.Context) context.Context {
	return context.WithValue(ctx, noSessionInvalidKey{}, true)
}

func skipsSessionInvalidLogout(ctx context.Context) bool {
	v, _ := ctx.Value(noSessionInvalidKey{}).(bool)
	return v
}

func doApiRequest(ctx context.Context, method, api string, req, resp any) (err error) {
	// Extract operationID from context and validate.
	//If ctx is empty, it may be because the ctx from the cmd's context is not passed in.
	operationID, _ := ctx.Value("operationID").(string)
	if operationID == "" {
		err := sdkerrs.ErrArgs.WrapMsg("call api operationID is empty")
		log.ZError(ctx, "ApiRequest", err, "type", "ctx not set operationID")
		return err
	}

	// Deferred function to log the result of the API call.
	defer func(start time.Time) {
		elapsed := time.Since(start).String()
		if err == nil {
			log.ZDebug(ctx, "CallApi success", "duration", elapsed, "api", api, "state", "success")
		} else {
			log.ZError(ctx, "CallApi error", err, "duration", elapsed, "api", api, "state", "failed")
		}
	}(time.Now())

	var reqBody []byte
	if method == http.MethodPost {
		// Serialize the request object to JSON.
		reqBody, err = json.Marshal(req)
		if err != nil {
			log.ZError(ctx, "ApiRequest", err, "type", "json.Marshal(req) failed")
			return sdkerrs.ErrSdkInternal.WrapMsg("json.Marshal(req) failed " + err.Error())
		}
	}

	// Construct the full API URL and create a new HTTP request with context.
	ctxInfo := ccontext.Info(ctx)
	reqUrl := ctxInfo.ApiAddr() + api
	var bodyReader io.Reader
	if method == http.MethodPost {
		bodyReader = bytes.NewReader(reqBody)
	}
	request, err := http.NewRequestWithContext(ctx, method, reqUrl, bodyReader)
	if err != nil {
		log.ZError(ctx, "ApiRequest", err, "type", "http.NewRequestWithContext failed")
		return sdkerrs.ErrSdkInternal.WrapMsg("sdk http.NewRequestWithContext failed " + err.Error())
	}

	// Set headers for the request.
	log.ZDebug(ctx, "ApiRequest", "method", method, "url", reqUrl, "bodyLen", len(reqBody))
	if method == http.MethodPost {
		request.ContentLength = int64(len(reqBody))
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("operationID", operationID)
	request.Header.Set("token", ctxInfo.Token())
	if wantsBearer(ctx) && strings.TrimSpace(ctxInfo.Token()) != "" {
		request.Header.Set("Authorization", "Bearer "+ctxInfo.Token())
	}
	request.Header.Set("Accept-Encoding", "gzip")

	// Send the request and receive the response.
	response, err := apiClientFor(ctx).Do(request)
	if err != nil {
		log.ZError(ctx, "ApiRequest", err, "type", "network error")
		return sdkerrs.ErrNetwork.WrapMsg("ApiPost http.Client.Do failed " + err.Error())
	}

	// Ensure the response body is closed after processing.
	defer response.Body.Close()
	var body io.ReadCloser
	switch contentEncoding := response.Header.Get("Content-Encoding"); contentEncoding {
	case "":
		body = response.Body
	case "gzip":
		body, err = gzip.NewReader(response.Body)
		if err != nil {
			log.ZError(ctx, "http response gzip NewReader failed", err, "url", reqUrl)
			return sdkerrs.ErrSdkInternal.WrapMsg("gzip NewReader failed " + err.Error())
		}

		defer body.Close()
	default:
		log.ZWarn(ctx, "http response content encoding not supported", nil, "url", reqUrl, "contentEncoding", contentEncoding)
		body = response.Body
	}
	// Read the response body.
	respBody, err := io.ReadAll(body)
	if err != nil {
		log.ZError(ctx, "ApiResponse", err, "type", "read body", "status", response.Status)
		return sdkerrs.ErrSdkInternal.WrapMsg("io.ReadAll(ApiResponse) failed " + err.Error())
	}

	// Log the response for debugging purposes.
	log.ZDebug(ctx, "ApiResponse", "url", reqUrl, "status", response.Status, "bodyLen", len(respBody))

	// Unmarshal the response body into the ApiResponse structure.
	var baseApi ApiResponse
	if err := json.Unmarshal(respBody, &baseApi); err != nil {
		log.ZError(ctx, "ApiResponse", err, "type", "api code parse")
		return sdkerrs.ErrSdkInternal.WrapMsg(fmt.Sprintf("api %s json.Unmarshal(%q, %T) failed %s", api, string(respBody), &baseApi, err.Error()))
	}

	// Check if the API returned an error code and handle it.
	if baseApi.ErrCode != 0 {
		err := sdkerrs.New(baseApi.ErrCode, baseApi.ErrMsg, baseApi.ErrDlt)
		if !skipsSessionInvalidLogout(ctx) {
			ccontext.GetApiErrCodeCallback(ctx).OnError(ctx, err)
		}
		log.ZError(ctx, "ApiResponse", err, "type", "api code error", "msg", baseApi.ErrMsg, "dlt", baseApi.ErrDlt)
		return err
	}

	// If no data is received, or it's null, return with no error.
	if resp == nil || len(baseApi.Data) == 0 || string(baseApi.Data) == "null" {
		return nil
	}

	// Unmarshal the actual data part of the response into the provided response object.
	if err := json.Unmarshal(baseApi.Data, resp); err != nil {
		log.ZError(ctx, "ApiResponse", err, "type", "api data parse", "data", string(baseApi.Data), "bind", fmt.Sprintf("%T", resp))
		return sdkerrs.ErrSdkInternal.WrapMsg(fmt.Sprintf("json.Unmarshal(%q, %T) failed %s", string(baseApi.Data), resp, err.Error()))
	}

	return nil
}

// CallApi wraps ApiPost to make an API call and unmarshal the response into a new instance of type T.
func CallApi[T any](ctx context.Context, api string, req any) (*T, error) {
	var resp T
	if err := ApiPost(ctx, api, req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CallApiGet wraps ApiGet to make a GET API call and unmarshal the response into a new instance of type T.
func CallApiGet[T any](ctx context.Context, api string) (*T, error) {
	var resp T
	if err := ApiGet(ctx, api, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetPageAll handles pagination for API requests. It iterates over pages of data until all data is retrieved.
// A is the request type with pagination support, B is the response type, and C is the type of data to be returned.
// The function fn processes each page of response data to extract a slice of C.
func GetPageAll[A interface {
	GetPagination() *sdkws.RequestPagination
}, B, C any](ctx context.Context, api string, req A, fn func(resp *B) []C) ([]C, error) {
	if req.GetPagination().ShowNumber <= 0 {
		req.GetPagination().ShowNumber = 50
	}
	var res []C
	for i := int32(0); ; i++ {
		req.GetPagination().PageNumber = i + 1
		memberResp, err := CallApi[B](ctx, api, req)
		if err != nil {
			return nil, err
		}
		list := fn(memberResp)
		res = append(res, list...)
		if len(list) < int(req.GetPagination().ShowNumber) {
			break
		}
	}
	return res, nil
}

func GetPageAllWithMaxNum[A interface {
	GetPagination() *sdkws.RequestPagination
}, B, C any](ctx context.Context, api string, req A, fn func(resp *B) []C, maxItems int) ([]C, error) {
	if req.GetPagination().ShowNumber <= 0 {
		req.GetPagination().ShowNumber = 50
	}
	var res []C
	totalFetched := 0
	for i := int32(0); ; i++ {
		req.GetPagination().PageNumber = i + 1
		memberResp, err := CallApi[B](ctx, api, req)
		if err != nil {
			return nil, err
		}
		list := fn(memberResp)
		res = append(res, list...)
		totalFetched += len(list)
		if len(list) < int(req.GetPagination().ShowNumber) || (maxItems > 0 && totalFetched >= maxItems) {
			break
		}
	}
	if maxItems > 0 && len(res) > maxItems {
		res = res[:maxItems]
	}
	return res, nil
}

func FetchAndInsertPagedData[RESP, L any](ctx context.Context, api string, req page.PageReq, fn func(resp *RESP) []L, batchInsertFn func(ctx context.Context, items []L) error,
	insertFn func(ctx context.Context, item L) error, maxItems int64) error {
	if req.GetPagination().ShowNumber <= 0 {
		req.GetPagination().ShowNumber = 50
	}
	var errSingle error
	var errList []error
	totalFetched := 0
	for i := int32(0); ; i++ {
		req.GetPagination().PageNumber = i + 1
		memberResp, err := CallApi[RESP](ctx, api, req)
		if err != nil {
			return err
		}
		list := fn(memberResp)
		if err := batchInsertFn(ctx, list); err != nil {
			for _, item := range list {
				errSingle = insertFn(ctx, item)
				if errSingle != nil {
					errList = append(errList, errs.New(errSingle.Error(), "item", item))
				}
			}
		}
		totalFetched += len(list)
		if len(list) < int(req.GetPagination().ShowNumber) || (maxItems > 0 && totalFetched >= int(maxItems)) {
			break
		}
	}
	if len(errList) > 0 {
		return errs.WrapMsg(errList[0], "batch insert failed due to data exception")
	}
	return nil
}

type pagination interface {
	GetPagination() *sdkws.RequestPagination
}

func PageNext[Req pagination, Resp any, Elem any](ctx context.Context, req Req, api func(ctx context.Context, req Req) (*Resp, error), fn func(*Resp) []Elem) ([]Elem, error) {
	if req.GetPagination() == nil {
		vof := reflect.ValueOf(req)
		for {
			if vof.Kind() == reflect.Ptr {
				vof = vof.Elem()
			} else {
				break
			}
		}
		if vof.Kind() != reflect.Struct {
			return nil, fmt.Errorf("request is not a struct")
		}
		fof := vof.FieldByName("Pagination")
		if !fof.IsValid() {
			return nil, fmt.Errorf("request is not valid Pagination field")
		}
		fof.Set(reflect.ValueOf(&sdkws.RequestPagination{}))
	}
	if req.GetPagination().PageNumber < 0 {
		req.GetPagination().PageNumber = 0
	}
	if req.GetPagination().ShowNumber <= 0 {
		req.GetPagination().ShowNumber = 200
	}
	var result []Elem
	for i := int32(0); ; i++ {
		req.GetPagination().PageNumber = i + 1
		resp, err := api(ctx, req)
		if err != nil {
			return nil, err
		}
		elems := fn(resp)
		result = append(result, elems...)
		if len(elems) < int(req.GetPagination().ShowNumber) {
			break
		}
	}
	return result, nil
}
