# 各语言绑定现状与集成边界

本文回答两个问题：当前能编译成哪些平台的库，以及“各平台引入库即可使用”还缺什么。

## 1. 当前可交付的绑定

| 目标语言/平台 | 产物 | 是否可直接引入 | 入口 |
| --- | --- | --- | --- |
| Go（Windows/Linux/macOS） | Go module | 是 | `import "github.com/aim-im/aim-core-sdk/v3/aim_sdk"` |
| Android（Java/Kotlin） | `aim_sdk.aar` | 是（需实现回调接口） | gomobile 生成的 `aim_sdk` 包 |
| iOS（Swift/Objective-C） | `AIMCore.xcframework` | 是（需实现回调协议） | gomobile 生成的 framework |
| Web（JavaScript） | `aim.wasm` | 是（需加载 `wasm_exec.js`） | `globalThis.initSDK` 等函数 |
| Windows/Linux/macOS 原生 | 无 | 否 | 当前没有 C ABI 动态库 |

Go 宿主、Android、iOS、Web 这四条路径的共同点是：SDK 本体是 Go，绑定层由 Go 工具链生成。它们不是“同一份二进制到处跑”，而是分别构建的产物。

## 2. 为什么 C/C++/C#/Qt/Python 现在不能直接引入

`aim_sdk` 是 Go 包，不是 C 动态库。仓库当前没有：

- `//export` 的 cgo 导出函数；
- 稳定的 C 头文件；
- 跨语言事件回调桥；
- `-buildmode=c-shared` 的构建目标。

因此不能把 `aim_sdk` 直接编译成 `aim_sdk.dll` / `libaim_sdk.so` 后给 C#、Qt、Python 调用。`go build -buildmode=c-shared` 即使能产出文件，没有导出函数也没有可调用的 API。

## 3. 要做到“各语言引入即用”，需要补什么

推荐分三层，不要试图用一个 Go 模块同时生成所有语言的原生库：

### 第一层：C ABI 核心库

新增 `capi/` 包，使用 cgo 导出稳定的 C 函数，例如：

```c
int  aim_sdk_init(const char *config_json);
int  aim_sdk_login(const char *operation_id, const char *user_id, const char *token);
int  aim_sdk_call(const char *method, const char *args_json, char **result_json);
void aim_sdk_set_event_callback(void (*cb)(const char *event_json));
void aim_sdk_free(char *p);
```

构建为：

```bash
go build -buildmode=c-shared -o libaim_sdk.so ./capi
go build -buildmode=c-shared -o libaim_sdk.dylib ./capi
go build -buildmode=c-shared -o aim_sdk.dll ./capi
```

这一层可被 C/C++、C#（P/Invoke）、Python（ctypes）、Rust（bindgen）、Node（ffi）直接加载。需要在每个目标 OS/架构上分别构建，并随包提供头文件和事件 JSON 协议。

### 第二层：语言薄封装

- C#：`AimSdk.cs` + `aim_sdk.dll`；
- Python：`aim_sdk.py` + `libaim_sdk.so`；
- Java 桌面：JNI 或 JNA；
- Node/Electron：优先用 WASM，原生场景用 ffi。

封装层只负责 JSON 序列化、回调线程切换和错误码映射，不复制业务逻辑。

### 第三层：移动端与 Web 保持现有产物

Android 用 `aim_sdk.aar`，iOS 用 `AIMCore.xcframework`，Web 用 `aim.wasm`。这三条路径已经由 gomobile/WASM 生成，不需要再走 C ABI。

## 4. 当前结论

- **能做到**：Go 宿主、Android、iOS、Web 按各自产物引入。
- **还做不到**：C/C++/C#/Qt/Python 直接加载一个通用库。
- **补齐条件**：新增 C ABI 导出层，并在 Windows/Linux/macOS 分别构建、签名、发布；随后为各语言提供薄封装。
- **不建议**：把 `aim_sdk` 直接改名为 `.dll` 或把 Go 包当 C 库交付，这会得到无法调用的空壳。

## 5. 验证状态

| 路径 | 状态 |
| --- | --- |
| Go 宿主 import + 链接 | PASS（Windows amd64，外部宿主工程） |
| Windows/Linux/macOS Go 库编译 | Windows PASS；Linux/macOS 未在本机运行验证 |
| Android AAR | NOT_TESTED（缺 NDK/gomobile） |
| iOS XCFramework | NOT_TESTED（需 macOS/Xcode） |
| WASM | NOT_TESTED（离线模块缓存缺 `coder/websocket`） |
| C ABI | 未实现 |
