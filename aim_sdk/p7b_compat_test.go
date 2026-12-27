package aim_sdk

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"aim/aim-sdk-core/aim_sdk_callback"
	"aim/aim-sdk-core/sdk_struct"
)

var updateP7BGolden = flag.Bool("p7b-update-golden", false, "update P7-B legacy API golden snapshots")

// TestP7BPublicAPISignatures freezes every exported package-level function in
// aim_sdk. The 136 business APIs audited in P7-A plus four exported helpers
// (Invoke, MethodKind, NewLoginMgr, CheckResourceLoad) must keep exact
// signatures. Any intentional API change requires explicit golden review.
func TestP7BPublicAPISignatures(t *testing.T) {
	got := collectExportedFuncSignatures(t)
	if len(got) == 0 {
		t.Fatal("no exported aim_sdk functions found")
	}
	apiCount := 0
	helpers := map[string]bool{
		"Invoke":            true,
		"MethodKind":        true,
		"NewLoginMgr":       true,
		"CheckResourceLoad": true,
	}
	for _, line := range got {
		name := strings.SplitN(line, " ", 2)[0]
		if !helpers[name] {
			apiCount++
		}
	}
	// 145 为 P7-B 基线；官方账号平台新增 16 个导出 API（aim_sdk/official.go）→ 161。
	const wantAPICount = 161
	if apiCount != wantAPICount {
		t.Fatalf("legacy business API count = %d, want %d", apiCount, wantAPICount)
	}

	path := filepath.Join("testdata", "p7b_public_api.golden.txt")
	if *updateP7BGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir golden: %v", err)
		}
		if err := os.WriteFile(path, []byte(strings.Join(got, "\n")+"\n"), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	wantBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -p7b-update-golden only for intentional changes): %v", err)
	}
	// 归一化 CRLF：Windows 检出的文本文件会被 autocrlf 转成 CRLF，
	// 而 golden 内容本身是 LF；不归一化会在干净检出上产生假失败。
	wantText := strings.ReplaceAll(string(wantBytes), "\r\n", "\n")
	want := strings.Split(strings.TrimSuffix(wantText, "\n"), "\n")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("aim_sdk exported signatures changed:\ngot %d lines, want %d lines\n%s", len(got), len(want), diffLines(want, got))
	}
}

func collectExportedFuncSignatures(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read aim_sdk dir: %v", err)
	}
	fset := token.NewFileSet()
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() {
				continue
			}
			var buf bytes.Buffer
			typ := *fn.Type
			if err := format.Node(&buf, token.NewFileSet(), &ast.FuncType{
				TypeParams: typ.TypeParams,
				Params:     typ.Params,
				Results:    typ.Results,
			}); err != nil {
				t.Fatalf("format %s: %v", fn.Name.Name, err)
			}
			sig := strings.Join(strings.Fields(buf.String()), " ")
			out = append(out, fn.Name.Name+" "+sig)
		}
	}
	sort.Strings(out)
	return out
}

func TestP7BInvokeRegistryCompatibility(t *testing.T) {
	// 136 为 P7-B 基线；官方账号平台新增 16 个统一方法（见 aim_sdk/official.go）→ 152。
	const wantRegistrySize = 152
	if len(invokeRegistry) != wantRegistrySize {
		t.Fatalf("invoke registry size = %d, want %d", len(invokeRegistry), wantRegistrySize)
	}
	keys := make([]string, 0, len(invokeRegistry))
	for k := range invokeRegistry {
		keys = append(keys, k)
		if MethodKind(k) == "" {
			t.Errorf("MethodKind(%q) is empty", k)
		}
		if rt := reflect.TypeOf(invokeRegistry[k]); rt == nil || rt.Kind() != reflect.Func {
			t.Errorf("registry entry %q is not a function", k)
		}
	}
	sort.Strings(keys)

	path := filepath.Join("testdata", "p7b_invoke_registry.golden.txt")
	got := strings.Join(keys, "\n") + "\n"
	if *updateP7BGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir golden: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	wantBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read registry golden: %v", err)
	}
	wantText := strings.ReplaceAll(string(wantBytes), "\r\n", "\n")
	if got != wantText {
		t.Fatalf("invoke registry keys changed:\n%s", diffLines(strings.Split(strings.TrimSpace(wantText), "\n"), keys))
	}
	if MethodKind("Login") != "async" || MethodKind("SendMessage") != "async" ||
		MethodKind("GetSdkVersion") != "sync" || MethodKind("CreateTextMessage") != "sync" {
		t.Fatalf("unexpected MethodKind mapping: Login=%s SendMessage=%s GetSdkVersion=%s CreateTextMessage=%s",
			MethodKind("Login"), MethodKind("SendMessage"), MethodKind("GetSdkVersion"), MethodKind("CreateTextMessage"))
	}
}

func TestP7BLegacyJSONAndCallbackCompatibility(t *testing.T) {
	// Base/SendMsgCallBack method sets must remain compatible with legacy adapters.
	var base aim_sdk_callback.Base = (*testResultCallback)(nil)
	var sendCB aim_sdk_callback.SendMsgCallBack = (*signalResultCallback)(nil)
	if base == nil || sendCB == nil {
		t.Fatal("legacy callback interfaces no longer assignable")
	}

	cfgJSON := `{"systemType":"windows","platformID":2,"apiAddr":"https://api.example","wsAddr":"wss://ws.example","dataDir":"/tmp/aim","logLevel":3,"isLogStandardOutput":true,"logFilePath":"/tmp/aim.log","isExternalExtensions":false}`
	var cfg sdk_struct.IMConfig
	if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
		t.Fatalf("unmarshal legacy IMConfig JSON: %v", err)
	}
	if cfg.PlatformID != 2 || cfg.DataDir != "/tmp/aim" || cfg.IsLogStandardOutput != true || cfg.ApiAddr != "https://api.example" {
		t.Fatalf("IMConfig fields changed: %+v", cfg)
	}
	roundTrip, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal IMConfig: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(roundTrip, &raw); err != nil {
		t.Fatalf("unmarshal marshaled IMConfig: %v", err)
	}
	for _, key := range []string{"systemType", "platformID", "apiAddr", "wsAddr", "dataDir", "logLevel", "isLogStandardOutput", "logFilePath", "isExternalExtensions"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("IMConfig JSON missing legacy key %q", key)
		}
	}

	// Invoke runtime contract: sync string result is returned verbatim; async
	// callback errors keep the legacy Base.OnError delivery path.
	version, err := Invoke(nil, "p7b-op", "GetSdkVersion", "")
	if err != nil || version == "" {
		t.Fatalf("Invoke GetSdkVersion = %q, %v", version, err)
	}
	if _, err := Invoke(nil, "p7b-op", "NoSuchMethod", ""); err == nil || !strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("unknown method error changed: %v", err)
	}
	cb := &signalResultCallback{done: make(chan struct{})}
	if _, err := Invoke(cb, "p7b-op", "Login", `["user","token"]`); err != nil {
		t.Fatalf("Invoke async Login returned local error: %v", err)
	}
	<-cb.done
	if cb.errMsg == "" {
		t.Fatalf("Login without init should deliver Base.OnError, got success=%q errCode=%d", cb.success, cb.errCode)
	}
}

func TestP7BDeclaredSDKStructJSONTags(t *testing.T) {
	// Freeze a representative legacy payload shape used by callback JSON.
	v := sdk_struct.MessageReceipt{
		GroupID:     "g1",
		UserID:      "u1",
		MsgIDList:   []string{"m1"},
		ReadTime:    10,
		MsgFrom:     1,
		ContentType: 101,
		SessionType: 2,
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal MessageReceipt: %v", err)
	}
	const want = `{"groupID":"g1","userID":"u1","msgIDList":["m1"],"readTime":10,"msgFrom":1,"contentType":101,"sessionType":2}`
	if string(b) != want {
		t.Fatalf("MessageReceipt JSON = %s, want %s", b, want)
	}
}

func diffLines(want, got []string) string {
	wantSet := map[string]bool{}
	for _, l := range want {
		wantSet[l] = true
	}
	gotSet := map[string]bool{}
	for _, l := range got {
		gotSet[l] = true
	}
	var b strings.Builder
	for _, l := range got {
		if !wantSet[l] {
			b.WriteString("+ " + l + "\n")
		}
	}
	for _, l := range want {
		if !gotSet[l] {
			b.WriteString("- " + l + "\n")
		}
	}
	return b.String()
}
