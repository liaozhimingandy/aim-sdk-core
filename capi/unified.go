//go:build cgo

// C ABI 统一协议导出：iOS / Android / Flutter / React Native 共用这一组函数。
//
// 设计约束：
//   - 方法名、参数、返回、错误码与 wasm 完全一致（都来自 bindings/unified）；
//   - 句柄由 aim_unified_open 返回，支持同进程多 Client；
//   - 事件通过 aim_unified_set_event_callback 回推，载荷是 EventEnvelope JSON；
//   - 媒体命令通过 aim_unified_set_engine_callback 下发，宿主执行后必须调用
//     aim_unified_engine_reply 回填结果，否则 Core 会按超时失败（不静默成功）。
package main

/*
#include <stdlib.h>

typedef void (*aim_unified_result_cb)(int code, const char* data, const char* err_msg, void* user_data);
typedef void (*aim_unified_event_cb)(const char* event_json, void* user_data);
typedef void (*aim_unified_engine_cb)(int cmd_id, const char* method, const char* params_json, void* user_data);

static void aim_unified_call_result(void* cb, int code, const char* data, const char* err_msg, void* user_data) {
	if (cb != NULL) {
		((aim_unified_result_cb)cb)(code, data, err_msg, user_data);
	}
}

static void aim_unified_call_event(void* cb, const char* event_json, void* user_data) {
	if (cb != NULL) {
		((aim_unified_event_cb)cb)(event_json, user_data);
	}
}

static void aim_unified_call_engine(void* cb, int cmd_id, const char* method, const char* params_json, void* user_data) {
	if (cb != NULL) {
		((aim_unified_engine_cb)cb)(cmd_id, method, params_json, user_data);
	}
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"aim/aim-sdk-core/bindings/unified"
)

var (
	unifiedMu       sync.Mutex
	unifiedCore     *unified.Core
	unifiedEventCB  unsafe.Pointer
	unifiedEventUD  unsafe.Pointer
	unifiedEngineCB unsafe.Pointer
	unifiedEngineUD unsafe.Pointer

	unifiedCmdSeq  uint64
	unifiedPending = map[uint64]chan unifiedEngineReply{}
	unifiedPendMu  sync.Mutex
)

type unifiedEngineReply struct {
	result map[string]interface{}
	errMsg string
}

func unifiedInstance() *unified.Core {
	unifiedMu.Lock()
	defer unifiedMu.Unlock()
	if unifiedCore != nil {
		return unifiedCore
	}
	unifiedCore = unified.NewCore(unified.WithEngine(cabiEngine{}))
	unifiedCore.SetEventSink(func(env unified.EventEnvelope) {
		unifiedMu.Lock()
		cb, ud := unifiedEventCB, unifiedEventUD
		unifiedMu.Unlock()
		if cb == nil {
			return
		}
		b, err := json.Marshal(env)
		if err != nil {
			return
		}
		cJSON := C.CString(string(b))
		C.aim_unified_call_event(cb, cJSON, ud)
		C.free(unsafe.Pointer(cJSON))
	})
	return unifiedCore
}

type cabiEngine struct{}

func (cabiEngine) Send(ctx context.Context, method string, params map[string]interface{}) (map[string]interface{}, error) {
	unifiedMu.Lock()
	cb, ud := unifiedEngineCB, unifiedEngineUD
	unifiedMu.Unlock()
	if cb == nil {
		return nil, fmt.Errorf("capi: engine callback not registered")
	}
	cmdID := atomic.AddUint64(&unifiedCmdSeq, 1)
	ch := make(chan unifiedEngineReply, 1)
	unifiedPendMu.Lock()
	unifiedPending[cmdID] = ch
	unifiedPendMu.Unlock()
	defer func() {
		unifiedPendMu.Lock()
		delete(unifiedPending, cmdID)
		unifiedPendMu.Unlock()
	}()

	pj, _ := json.Marshal(params)
	cMethod := C.CString(method)
	cParams := C.CString(string(pj))
	C.aim_unified_call_engine(cb, C.int(cmdID), cMethod, cParams, ud)
	C.free(unsafe.Pointer(cMethod))
	C.free(unsafe.Pointer(cParams))

	select {
	case r := <-ch:
		if r.errMsg != "" {
			return nil, fmt.Errorf("capi: engine %s failed: %s", method, r.errMsg)
		}
		return r.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

//export aim_unified_set_event_callback
func aim_unified_set_event_callback(cb unsafe.Pointer, userData unsafe.Pointer) {
	unifiedMu.Lock()
	unifiedEventCB, unifiedEventUD = cb, userData
	unifiedMu.Unlock()
	unifiedInstance() // 确保 sink 已安装
}

//export aim_unified_set_engine_callback
func aim_unified_set_engine_callback(cb unsafe.Pointer, userData unsafe.Pointer) {
	unifiedMu.Lock()
	unifiedEngineCB, unifiedEngineUD = cb, userData
	unifiedMu.Unlock()
}

//export aim_unified_open
func aim_unified_open(configJSON *C.char) *C.char {
	handle, err := unifiedInstance().Open(C.GoString(configJSON))
	out := map[string]interface{}{"ok": err == nil, "protocol": unified.ProtocolVersion}
	if err != nil {
		out["error"] = unified.AsError(err)
	} else {
		out["handle"] = handle
	}
	b, _ := json.Marshal(out)
	return C.CString(string(b))
}

//export aim_unified_call
func aim_unified_call(handle, method, argsJSON *C.char, cb unsafe.Pointer, userData unsafe.Pointer) C.int {
	h, m, a := C.GoString(handle), C.GoString(method), C.GoString(argsJSON)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), clientCallTimeout)
		defer cancel()
		res, err := unifiedInstance().Call(ctx, h, m, a)
		if err != nil {
			ue := unified.AsError(err)
			errJSON, _ := json.Marshal(ue)
			cCode := C.int(ue.Code)
			cErr := C.CString(string(errJSON))
			C.aim_unified_call_result(cb, cCode, nil, cErr, userData)
			C.free(unsafe.Pointer(cErr))
			return
		}
		cData := C.CString(res)
		C.aim_unified_call_result(cb, C.int(unified.CodeOK), cData, nil, userData)
		C.free(unsafe.Pointer(cData))
	}()
	return C.int(unified.CodeOK)
}

//export aim_unified_close
func aim_unified_close(handle *C.char) *C.char {
	if err := unifiedInstance().Close(C.GoString(handle)); err != nil {
		ue := unified.AsError(err)
		b, _ := json.Marshal(ue)
		return C.CString(string(b))
	}
	return C.CString("")
}

//export aim_unified_engine_event
func aim_unified_engine_event(handle, eventJSON *C.char) *C.char {
	if err := unifiedInstance().HandleEngineEvent(C.GoString(handle), C.GoString(eventJSON)); err != nil {
		ue := unified.AsError(err)
		b, _ := json.Marshal(ue)
		return C.CString(string(b))
	}
	return C.CString("")
}

//export aim_unified_engine_reply
func aim_unified_engine_reply(cmdID C.int, resultJSON, errMsg *C.char) {
	id := uint64(cmdID)
	var params map[string]interface{}
	if resultJSON != nil {
		if raw := C.GoString(resultJSON); raw != "" {
			_ = json.Unmarshal([]byte(raw), &params)
		}
	}
	msg := ""
	if errMsg != nil {
		msg = C.GoString(errMsg)
	}
	unifiedPendMu.Lock()
	ch, ok := unifiedPending[id]
	unifiedPendMu.Unlock()
	if ok {
		ch <- unifiedEngineReply{result: params, errMsg: msg}
	}
}

// 与 wasm 入口一致的单次调用超时。
const clientCallTimeout = 60 * time.Second
