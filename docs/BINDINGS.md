# 各语言绑定与 C ABI

本文说明 AIM SDK 当前能为哪些平台产出“引入即可用”的库，以及各语言的实际集成方式。

## 1. 产物矩阵

| 目标 | 产物 | 入口 | 状态 |
| --- | --- | --- | --- |
| Go | Go module | `import ".../aim_sdk"` | 已测试 |
| Android Java/Kotlin | `aim_sdk.aar` | `make android`（gomobile，含 `aim_sdk_callback`） | 需 NDK，未实测 |
| iOS Swift/ObjC | `AIMCore.xcframework`（静态库）+ SwiftPM 包 | `make ios`（`scripts/build-ios-xcframework.sh`） | 需 macOS/Xcode；CI 构建并校验切片 |
| iOS（旧） | gomobile 绑定 | `make ios-gomobile` | 旧 API 面，仅兼容早期接入 |
| Web JS | `aim.wasm` | `wasm_exec.js` + `initSDK` | 需按 WASM 目标构建 |
| C / C++ / Qt | `aim_sdk.dll`、`libaim_sdk.so`、`libaim_sdk.dylib` + `aim_sdk.h` | C ABI | Linux 已实测；Windows/macOS 有构建脚本/CI |
| C# / .NET | 同 C ABI + `AimSdk.cs` | P/Invoke | Linux .NET 8 已实测 |
| Python | 同 C ABI + `aim_sdk.py` | ctypes | Linux 已实测 |
| Java 桌面 | 同 C ABI + `AimSdk.java` | JNA | Linux JNA 5.14 已实测 |
| Node.js / Electron | 同 C ABI + `bindings/nodejs/aim_sdk.js` | koffi FFI | Linux Node 22 已实测 |
| Rust | 同 C ABI | `libloading` / `bindgen` | 接口可用，未实测 |

移动端和 Web 不使用 C ABI；它们继续走 gomobile / WASM，避免把移动端生命周期和桌面线程模型混在一起。

## 2. C ABI

头文件：`capi/aim_sdk.h`

```c
typedef void (*aim_event_cb)(const char *event_json, void *user_data);
typedef void (*aim_result_cb)(int code, const char *data,
                              const char *err_msg, void *user_data);

char *aim_sdk_version(void);
void  aim_sdk_free_string(char *value);
void  aim_sdk_set_event_callback(aim_event_cb cb, void *user_data);
int   aim_sdk_init(const char *config_json, const char *operation_id);
void  aim_sdk_uninit(const char *operation_id);
int   aim_sdk_login(const char *user_id, const char *token,
                    const char *operation_id, aim_result_cb cb, void *user_data);
int   aim_sdk_logout(const char *operation_id, aim_result_cb cb, void *user_data);
int   aim_sdk_call(const char *method, const char *args_json,
                   const char *operation_id, aim_result_cb cb, void *user_data);
int   aim_sdk_get_login_status(const char *operation_id);
char *aim_sdk_get_login_user_id(void);
```

约定：

- 所有字符串 UTF-8；回调里的字符串只在回调期间有效，宿主需要自行复制。
- `aim_sdk_call` 的 `method` 是 Go 导出函数名，例如 `GetAllConversationList`、`SendMessage`。
- `args_json` 是 JSON 数组，对应函数在 `callback` / `operationID` 之后的参数，按声明顺序。
- 回调式 API 通过 `aim_result_cb` 异步返回；同步 API 也通过同一个回调返回，运行在工作 goroutine。
- `code == 0` 表示成功，负值表示本地参数错误或调用失败。
- 事件通过 `aim_event_cb` 返回，格式为 `{"event":"OnRecvNewMessage","data":{...}}`。

`method` 覆盖 `aim_sdk` 包全部 124 个导出函数（`InitSDK`、`UnInitSDK`、`Set*Listener` 由专门入口处理）。注册表由 `tools/geninvoke` 从源码自动生成，新增导出函数后执行：

```bash
go run ./tools/geninvoke
```

## 3. 构建

Linux：

```bash
./scripts/build-capi.sh
# 输出 build/libaim_sdk.so、build/aim_sdk.h
```

Windows：

```powershell
.\scripts\build-capi.ps1
# 输出 build\aim_sdk.dll、build\aim_sdk.h
```

macOS：

```bash
./scripts/build-capi.sh
# 输出 build/libaim_sdk.dylib
```

或：

```bash
make build-capi
```

要求 `CGO_ENABLED=1` 和 64 位 C 编译器。Windows 不能使用 32 位 MinGW，否则会报 `64-bit mode not compiled in`。

## 4. 各语言封装

### Python

```python
from aim_sdk import AimSdk

sdk = AimSdk("./libaim_sdk.so")
sdk.on_event(lambda e: print(e))
print(sdk.version())
print(sdk.call_sync("GetSdkVersion"))
```

文件：`bindings/python/aim_sdk.py`

### C#

```csharp
var sdk = new AimSdk();
Console.WriteLine(sdk.Version());
var r = sdk.CallSync("GetSdkVersion");
```

文件：`bindings/dotnet/AimSdk/AimSdk.cs`

### Java

```java
AimSdk sdk = new AimSdk();
System.out.println(sdk.version());
AimSdk.CallResult r = sdk.callSync("GetSdkVersion", "[]", "op", 30000);
```

文件：`bindings/java/AimSdk.java`，依赖 `jna.jar`，运行时加 `-Djna.library.path=<目录>`。

### C/C++/Qt

直接包含 `aim_sdk.h`，链接 `aim_sdk.lib` / `libaim_sdk.so` / `libaim_sdk.dylib`。示例见 `examples/capi/smoke.c`。

Qt 工程把库加入 `LIBS += -L$$PWD/lib -laim_sdk`，头文件加入 `INCLUDEPATH`，回调里把 JSON 转成 Qt 类型即可。

## 5. 验证状态

| 项目 | 结果 |
| --- | --- |
| `go build ./...`（CGO=0） | PASS |
| `go vet ./...` | PASS |
| `go test ./...` | PASS |
| C ABI `libaim_sdk.so` 构建 | PASS（Linux amd64，gcc 11） |
| C 冒烟测试 | PASS |
| Python ctypes 冒烟 | PASS |
| C# .NET 8 冒烟 | PASS |
| Java JNA 5.14 冒烟 | PASS |
| Node.js koffi 冒烟 | PASS（Node 22 / koffi 3.5） |
| Windows DLL | 需 64 位 MinGW/MSVC，CI 已配置 |
| Android/iOS/WASM | 未在本轮环境验证 |

C ABI 已验证同步方法、未知方法、未初始化登录错误链路；完整登录、消息收发需要可用的 AIM Server 才能做端到端验证。Node 冒烟还验证了异步登录回调。
