// genprotocol 导出跨语言协议清单（方法/错误码/版本）。
//
// 用法：
//
//	go run ./tools/genprotocol            # 写 spec/aim-protocol.json
//	go run ./tools/genprotocol -stdout    # 打到标准输出（供一致性脚本比对）
//	go run ./tools/genprotocol -check     # 只校验仓库里的 spec 是否与 Go 一致
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"aim/aim-sdk-core/bindings/unified"
)

type errorCode struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

type spec struct {
	Protocol string      `json:"protocol"`
	Methods  []string    `json:"methods"`
	Events   []string    `json:"events"`
	Errors   []errorCode `json:"errors"`
}

func build() spec {
	return spec{
		Protocol: unified.ProtocolVersion,
		Methods:  unified.MethodNames(),
		Events:   unified.EventNames(),
		Errors: []errorCode{
			{"ok", unified.CodeOK},
			{"invalidArgument", unified.CodeInvalidArgument},
			{"notInitialized", unified.CodeNotInitialized},
			{"notLoggedIn", unified.CodeNotLoggedIn},
			{"alreadyInitialized", unified.CodeAlreadyInitialized},
			{"unknownMethod", unified.CodeUnknownMethod},
			{"internal", unified.CodeInternal},
			{"callNotFound", unified.CodeCallNotFound},
			{"illegalTransition", unified.CodeIllegalTransition},
			{"noPermission", unified.CodeNoPermission},
			{"callBusy", unified.CodeCallBusy},
			{"callTerminated", unified.CodeCallTerminated},
			{"rtcDisabled", unified.CodeRTCDisabled},
			{"rtcInvalidArgs", unified.CodeRTCInvalidArgs},
			{"deviceUnauthorized", unified.CodeDeviceUnauthorized},
			{"groupCallNotFound", unified.CodeGroupCallNotFound},
			{"groupCallFull", unified.CodeGroupCallFull},
			{"groupCallActive", unified.CodeGroupCallActive},
			{"notGroupMember", unified.CodeNotGroupMember},
			{"groupForbidden", unified.CodeGroupForbidden},
			{"engineNotReady", unified.CodeEngineNotReady},
			{"mediaNotConnected", unified.CodeMediaNotConnected},
			{"inviteNotFound", unified.CodeInviteNotFound},
			{"inviteExpired", unified.CodeInviteExpired},
			{"inviteRevoked", unified.CodeInviteRevoked},
			{"inviteExhausted", unified.CodeInviteExhausted},
			{"inviteNoPermission", unified.CodeInviteNoPermission},
			{"inviteTargetNotFound", unified.CodeInviteTargetNotFound},
			{"inviteFriendRequestExists", unified.CodeInviteFriendRequestExists},
			{"inviteGroupMemberExists", unified.CodeInviteGroupMemberExists},
			{"inviteGroupFull", unified.CodeInviteGroupFull},
			{"inviteGroupMemberBanned", unified.CodeInviteGroupMemberBanned},
		},
	}
}

func main() {
	stdout := flag.Bool("stdout", false, "print spec to stdout")
	check := flag.Bool("check", false, "verify committed spec matches Go")
	path := flag.String("path", "spec/aim-protocol.json", "spec path")
	flag.Parse()

	current := build()
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal: %v\n", err)
		os.Exit(1)
	}
	data = append(data, '\n')

	switch {
	case *stdout:
		os.Stdout.Write(data)
	case *check:
		existing, err := os.ReadFile(*path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", *path, err)
			os.Exit(1)
		}
		var got spec
		if err := json.Unmarshal(existing, &got); err != nil {
			fmt.Fprintf(os.Stderr, "parse %s: %v\n", *path, err)
			os.Exit(1)
		}
		if got.Protocol != current.Protocol || len(got.Methods) != len(current.Methods) || len(got.Events) != len(current.Events) || len(got.Errors) != len(current.Errors) {
			fmt.Fprintf(os.Stderr, "spec drift: protocol=%s methods=%d errors=%d\n", got.Protocol, len(got.Methods), len(got.Errors))
			os.Exit(1)
		}
		for i := range current.Methods {
			if got.Methods[i] != current.Methods[i] {
				fmt.Fprintf(os.Stderr, "method[%d] drift: %q != %q\n", i, got.Methods[i], current.Methods[i])
				os.Exit(1)
			}
		}
		for i := range current.Errors {
			if got.Errors[i] != current.Errors[i] {
				fmt.Fprintf(os.Stderr, "error[%d] drift: %+v != %+v\n", i, got.Errors[i], current.Errors[i])
				os.Exit(1)
			}
		}
		fmt.Println("spec OK:", len(current.Methods), "methods,", len(current.Events), "events,", len(current.Errors), "error codes")
	default:
		if err := os.MkdirAll(filepath.Dir(*path), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*path, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("wrote", *path)
	}
}
