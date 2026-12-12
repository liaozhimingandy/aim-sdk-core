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

//go:generate go run ../tools/geninvoke

package aim_sdk

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime/debug"
	"strings"

	"github.com/aim-im/aim-core-sdk/v3/aim_sdk_callback"
)

// Invoke is the generic JSON entry used by non-Go bindings (C ABI, C#, Python,
// Java desktop, Rust). It calls an exported aim_sdk function by name.
//
// method is the Go function name, for example "Login" or "SendMessage".
// argsJSON is a JSON array whose items map to the parameters after the optional
// callback and operationID, in declaration order. When the target function has
// exactly one parameter, a bare JSON value is also accepted.
//
// Callback-style functions return an empty string immediately and deliver the
// result through callback. Synchronous functions return their result as JSON.
func Invoke(callback aim_sdk_callback.SendMsgCallBack, operationID, method, argsJSON string) (string, error) {
	fn, ok := invokeRegistry[method]
	if !ok {
		return "", fmt.Errorf("aim_sdk: unknown method %q", method)
	}
	if operationID == "" {
		return "", fmt.Errorf("aim_sdk: operationID is empty")
	}

	fnValue := reflect.ValueOf(fn)
	fnType := fnValue.Type()
	if fnType.Kind() != reflect.Func {
		return "", fmt.Errorf("aim_sdk: %s is not a function", method)
	}

	rawArgs, err := decodeArgs(argsJSON, fnType, method)
	if err != nil {
		return "", err
	}

	in := make([]reflect.Value, 0, fnType.NumIn())
	argIndex := 0
	for i := 0; i < fnType.NumIn(); i++ {
		paramType := fnType.In(i)
		switch {
		case paramType == reflect.TypeOf((*aim_sdk_callback.Base)(nil)).Elem():
			if isNilInterface(callback) {
				return "", fmt.Errorf("aim_sdk: %s requires a callback", method)
			}
			in = append(in, reflect.ValueOf(callback))
		case paramType == reflect.TypeOf((*aim_sdk_callback.SendMsgCallBack)(nil)).Elem():
			if isNilInterface(callback) {
				return "", fmt.Errorf("aim_sdk: %s requires a message callback", method)
			}
			in = append(in, reflect.ValueOf(callback))
		case paramType.Kind() == reflect.String && i <= 1 && isOperationIDPosition(fnType, i):
			in = append(in, reflect.ValueOf(operationID))
		default:
			if argIndex >= len(rawArgs) {
				return "", fmt.Errorf("aim_sdk: %s missing argument %d", method, argIndex)
			}
			value, err := convertJSONArg(rawArgs[argIndex], paramType)
			if err != nil {
				return "", fmt.Errorf("aim_sdk: %s argument %d: %w", method, argIndex, err)
			}
			in = append(in, value)
			argIndex++
		}
	}
	if argIndex != len(rawArgs) {
		return "", fmt.Errorf("aim_sdk: %s expects %d arguments, got %d", method, argIndex, len(rawArgs))
	}

	var out []reflect.Value
	var panicErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicErr = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
			}
		}()
		out = fnValue.Call(in)
	}()
	if panicErr != nil {
		return "", panicErr
	}

	if len(out) > 0 {
		last := out[len(out)-1]
		if last.Type().Implements(reflect.TypeOf((*error)(nil)).Elem()) {
			if !last.IsNil() {
				return "", last.Interface().(error)
			}
			out = out[:len(out)-1]
		}
	}
	if len(out) == 0 {
		return "", nil
	}
	if len(out) == 1 {
		return marshalResult(out[0])
	}
	values := make([]any, 0, len(out))
	for _, value := range out {
		values = append(values, value.Interface())
	}
	encoded, err := json.Marshal(values)
	return string(encoded), err
}

// MethodKind reports how Invoke delivers the result for a method: "async" for
// callback-style APIs and "sync" for direct-return APIs.
func MethodKind(method string) string {
	fn, ok := invokeRegistry[method]
	if !ok {
		return ""
	}
	fnType := reflect.TypeOf(fn)
	if fnType.NumIn() == 0 {
		return "sync"
	}
	first := fnType.In(0)
	if first == reflect.TypeOf((*aim_sdk_callback.Base)(nil)).Elem() ||
		first == reflect.TypeOf((*aim_sdk_callback.SendMsgCallBack)(nil)).Elem() {
		return "async"
	}
	return "sync"
}

func isNilInterface(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func isOperationIDPosition(fnType reflect.Type, index int) bool {
	if index == 0 {
		return fnType.In(0).Kind() == reflect.String
	}
	if index == 1 {
		return fnType.In(0) == reflect.TypeOf((*aim_sdk_callback.Base)(nil)).Elem() ||
			fnType.In(0) == reflect.TypeOf((*aim_sdk_callback.SendMsgCallBack)(nil)).Elem()
	}
	return false
}

func decodeArgs(argsJSON string, fnType reflect.Type, method string) ([]json.RawMessage, error) {
	argsJSON = strings.TrimSpace(argsJSON)
	if argsJSON == "" || argsJSON == "null" {
		return nil, nil
	}

	expected := 0
	for i := 0; i < fnType.NumIn(); i++ {
		paramType := fnType.In(i)
		if paramType == reflect.TypeOf((*aim_sdk_callback.Base)(nil)).Elem() ||
			paramType == reflect.TypeOf((*aim_sdk_callback.SendMsgCallBack)(nil)).Elem() {
			continue
		}
		if paramType.Kind() == reflect.String && isOperationIDPosition(fnType, i) {
			continue
		}
		expected++
	}

	var args []json.RawMessage
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		if expected == 1 {
			args = []json.RawMessage{json.RawMessage(argsJSON)}
		} else {
			return nil, fmt.Errorf("aim_sdk: %s argsJSON must be a JSON array: %w", method, err)
		}
	}
	return args, nil
}

func convertJSONArg(raw json.RawMessage, target reflect.Type) (reflect.Value, error) {
	if target.Kind() == reflect.Ptr {
		value := reflect.New(target.Elem())
		if err := json.Unmarshal(raw, value.Interface()); err != nil {
			return reflect.Value{}, err
		}
		return value, nil
	}
	value := reflect.New(target)
	if err := json.Unmarshal(raw, value.Interface()); err != nil {
		return reflect.Value{}, err
	}
	return value.Elem(), nil
}

func marshalResult(value reflect.Value) (string, error) {
	if value.Kind() == reflect.String {
		return value.String(), nil
	}
	if value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.Uint8 {
		return string(value.Bytes()), nil
	}
	encoded, err := json.Marshal(value.Interface())
	return string(encoded), err
}
