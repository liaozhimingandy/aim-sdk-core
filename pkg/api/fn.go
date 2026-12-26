package api

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"aim/aim-sdk-core/pkg/network"
	"github.com/aim-im/aim-protocol/sdkws"
)

func newApi[Req, Resp any](api string) Api[Req, Resp] {
	return Api[Req, Resp]{
		api: api,
	}
}

// NewApi 用于路径带变量的接口（例如 /auth/devices/{id}/revoke）。
// 调用方负责把变量拼进 path，SDK 不在这里做模板解析，避免出现两套拼路径的方式。
func NewApi[Req, Resp any](path string) Api[Req, Resp] {
	return Api[Req, Resp]{api: path}
}

// newApiGet 声明一个用 HTTP GET 调用的接口；入参结构体按 json tag 生成 query string。
func newApiGet[Req, Resp any](api string) Api[Req, Resp] {
	return Api[Req, Resp]{api: api, get: true}
}

type Api[Req, Resp any] struct {
	api string
	get bool
}

func (a Api[Req, Resp]) Invoke(ctx context.Context, req *Req) (*Resp, error) {
	var resp Resp
	if err := network.ApiPost(ctx, a.api, req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Call 按声明时的 HTTP 方法调用；GET 接口不再需要调用方自己拼 query。
func (a Api[Req, Resp]) Call(ctx context.Context, req *Req) (*Resp, error) {
	if !a.get {
		return a.Invoke(ctx, req)
	}
	var resp Resp
	path := a.api
	if q := encodeQuery(req); q != "" {
		path += "?" + q
	}
	if err := network.ApiGet(ctx, path, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// encodeQuery 把结构体按 json tag 拼成 query string，零值字段跳过。
func encodeQuery(req any) string {
	if req == nil {
		return ""
	}
	v := reflect.ValueOf(req)
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return ""
	}
	t := v.Type()
	values := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := f.Tag.Get("json")
		if idx := strings.IndexByte(name, ','); idx >= 0 {
			name = name[:idx]
		}
		if name == "" || name == "-" {
			continue
		}
		fv := v.Field(i)
		var raw string
		switch fv.Kind() {
		case reflect.String:
			if fv.String() == "" {
				continue
			}
			raw = fv.String()
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			if fv.Int() == 0 {
				continue
			}
			raw = strconv.FormatInt(fv.Int(), 10)
		case reflect.Bool:
			if !fv.Bool() {
				continue
			}
			raw = "true"
		default:
			continue
		}
		values = append(values, url.QueryEscape(name)+"="+url.QueryEscape(raw))
	}
	return strings.Join(values, "&")
}

func (a Api[Req, Resp]) Execute(ctx context.Context, req *Req) error {
	_, err := a.Invoke(ctx, req)
	return err
}

func (a Api[Req, Resp]) Route() string {
	return a.api
}

// ExtractField is a generic function that extracts a field from the response of a given function.
func ExtractField[A, B, C any](ctx context.Context, fn func(ctx context.Context, req *A) (*B, error), req *A, get func(*B) C) (C, error) {
	resp, err := fn(ctx, req)
	if err != nil {
		var c C
		return c, err
	}
	return get(resp), nil
}

type pagination interface {
	GetPagination() *sdkws.RequestPagination
}

func Page[Req pagination, Resp any, Elem any](ctx context.Context, req Req, api func(ctx context.Context, req Req) (*Resp, error), fn func(*Resp) []Elem) ([]Elem, error) {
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
