//go:build js && wasm

// Command aimweb 是 Web SDK 的 WASM 入口：把 bindings/unified 的 JSON 协议暴露给 JS。
//
// 与旧 wasm/cmd（Legacy 全局函数 + IndexedDB）并存，互不影响：本入口只服务 P7-D
// 统一协议，方法名/参数/错误码与 iOS/Android/Flutter/RN 完全一致。
//
// JS 侧契约（由 packages/web 封装，普通开发者不需要直接调用）：
//
//	aimUnifiedOpen(configJSON) -> {ok, handle, error}
//	aimUnifiedCall(handle, method, argsJSON, cbID) -> void；完成后调用
//	                                              __aimUnifiedResult(cbID, resultJSON, errorJSON)
//	aimUnifiedClose(handle) -> errorJSON
//	aimUnifiedEngineEvent(handle, eventJSON) -> errorJSON
//	aimUnifiedEngineReply(cmdID, resultJSON, errorJSON) -> void
//
// Go → JS：__aimUnifiedEvent(envelopeJSON)、__aimEngineSend(cmdID, method, paramsJSON)
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"

	"aim/aim-sdk-core/bindings/unified"
)

var (
	core       *unified.Core
	coreOnce   sync.Once
	cmdSeq     uint64
	pendingMu  sync.Mutex
	pendingCmd = map[uint64]chan engineReply{}
)

type engineReply struct {
	result map[string]interface{}
	err    string
}

func getCore() *unified.Core {
	coreOnce.Do(func() {
		core = unified.NewCore(unified.WithEngine(jsEngineBridge{}))
		core.SetEventSink(func(env unified.EventEnvelope) {
			emit("__aimUnifiedEvent", env)
		})
	})
	return core
}

func emit(name string, v interface{}) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fn := js.Global().Get(name)
	if fn.Type() != js.TypeFunction {
		return
	}
	// 事件回调异常不能拖垮 Go runtime。
	defer func() { _ = recover() }()
	fn.Invoke(string(b))
}

type jsEngineBridge struct{}

// Send 把媒体命令交给 JS（livekit-client 适配层），等待其回调结果。
// 阻塞的是当前 goroutine，Go runtime 会把控制权交回 JS 事件循环，不会卡死主线程。
func (jsEngineBridge) Send(ctx context.Context, method string, params map[string]interface{}) (map[string]interface{}, error) {
	fn := js.Global().Get("__aimEngineSend")
	if fn.Type() != js.TypeFunction {
		return nil, fmt.Errorf("web: engine bridge missing (__aimEngineSend)")
	}
	cmdID := atomic.AddUint64(&cmdSeq, 1)
	ch := make(chan engineReply, 1)
	pendingMu.Lock()
	pendingCmd[cmdID] = ch
	pendingMu.Unlock()
	defer func() {
		pendingMu.Lock()
		delete(pendingCmd, cmdID)
		pendingMu.Unlock()
	}()

	pj, _ := json.Marshal(params)
	fn.Invoke(int(cmdID), method, string(pj))

	select {
	case r := <-ch:
		if r.err != "" {
			return nil, fmt.Errorf("web: engine %s failed: %s", method, r.err)
		}
		return r.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(20 * time.Second):
		return nil, fmt.Errorf("web: engine %s timeout", method)
	}
}

func main() {
	js.Global().Set("aimUnifiedOpen", js.FuncOf(open))
	js.Global().Set("aimUnifiedCall", js.FuncOf(call))
	js.Global().Set("aimUnifiedClose", js.FuncOf(closeHandle))
	js.Global().Set("aimUnifiedEngineEvent", js.FuncOf(engineEvent))
	js.Global().Set("aimUnifiedEngineReply", js.FuncOf(engineReplyFunc))
	fmt.Println("aim unified wasm ready", unified.ProtocolVersion)
	<-make(chan bool)
}

func open(this js.Value, args []js.Value) interface{} {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("aimUnifiedOpen panic:", r, string(debug.Stack()))
		}
	}()
	cfg := ""
	if len(args) > 0 {
		cfg = args[0].String()
	}
	handle, err := getCore().Open(cfg)
	out := map[string]interface{}{"ok": err == nil}
	if err != nil {
		out["error"] = err
	} else {
		out["handle"] = handle
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func call(this js.Value, args []js.Value) interface{} {
	if len(args) < 4 {
		return nil
	}
	handle, method, argsJSON, cbID := args[0].String(), args[1].String(), args[2].String(), args[3].Int()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				result(cbID, "", fmt.Sprintf("panic: %v", r))
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		res, err := getCore().Call(ctx, handle, method, argsJSON)
		emitResult(cbID, res, err)
	}()
	return nil
}

func emitResult(cbID int, res string, err error) {
	if err != nil {
		// 必须回传结构化错误 JSON：JS 侧按 code/kind 分派，不能依赖字符串匹配。
		if ue := unified.AsError(err); ue != nil {
			if b, mErr := json.Marshal(ue); mErr == nil {
				result(cbID, "", string(b))
				return
			}
		}
		result(cbID, "", err.Error())
		return
	}
	result(cbID, res, "")
}

func result(cbID int, res, errJSON string) {
	fn := js.Global().Get("__aimUnifiedResult")
	if fn.Type() != js.TypeFunction {
		return
	}
	fn.Invoke(cbID, res, errJSON)
}

func closeHandle(this js.Value, args []js.Value) interface{} {
	if len(args) < 1 {
		return `{"code":4001,"kind":"invalid_argument","message":"handle required"}`
	}
	err := getCore().Close(args[0].String())
	if err != nil {
		b, _ := json.Marshal(err)
		return string(b)
	}
	return ""
}

func engineEvent(this js.Value, args []js.Value) interface{} {
	if len(args) < 2 {
		return `{"code":4001,"kind":"invalid_argument","message":"handle and event required"}`
	}
	if err := getCore().HandleEngineEvent(args[0].String(), args[1].String()); err != nil {
		b, _ := json.Marshal(err)
		return string(b)
	}
	return ""
}

func engineReplyFunc(this js.Value, args []js.Value) interface{} {
	if len(args) < 3 {
		return nil
	}
	cmdID := uint64(args[0].Int())
	raw, errJSON := args[1].String(), args[2].String()
	var params map[string]interface{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &params)
	}
	pendingMu.Lock()
	ch, ok := pendingCmd[cmdID]
	pendingMu.Unlock()
	if ok {
		ch <- engineReply{result: params, err: errJSON}
	}
	return nil
}
