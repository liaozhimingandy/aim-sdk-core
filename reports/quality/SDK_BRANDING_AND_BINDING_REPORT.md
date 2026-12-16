# AIM SDK 品牌统一与多语言绑定报告

日期：2026-12-12
仓库：`D:\temp\im\workspace\aim-core-sdk`
分支：`quality/code-audit`

## 1. 本轮改动

### 1.1 对外包与产物改名

| 项目 | 改前 | 改后 |
| --- | --- | --- |
| Go 对外包目录/包名 | `open_im_sdk` | `aim_sdk` |
| 回调包目录/包名 | `open_im_sdk_callback` | `aim_sdk_callback` |
| Android 产物 | `open_im_sdk.aar` | `aim_sdk.aar` |
| iOS 产物 | `OpenIMCore.xcframework` | `AIMCore.xcframework` |
| WASM 产物 | `openIM.wasm` | `aim.wasm` |
| 日志前缀 | `open-im-sdk-core.<日期>` | `aim-sdk-core.<日期>` |
| SDK 内嵌版本 | `v3.8.3-patch.15` | `v0.1.0` |

同步修改了 Makefile、`.goreleaser.yaml`、`.github/workflows/sdk-releaser.yml`、README、构建/平台/协议/独立性文档，以及全部 Go import、WASM 包装和测试引用。

### 1.2 本地数据库改名与无损迁移

SQLite 文件从：

```text
OpenIM_<版本>_<用户ID>.db
```

改为：

```text
AIM_<版本>_<用户ID>.db
```

`pkg/db/db_init.go` 新增 `databaseFilePath`：

1. 优先使用已存在的 `AIM_*.db`；
2. 如果不存在、但存在旧 `OpenIM_*.db`，自动重命名；
3. 同步迁移 `-wal`、`-shm` 边车文件，避免 WAL 数据丢失；
4. 两边都存在时保留旧文件，不覆盖新库；
5. 重命名失败时返回错误，不静默新建空库。

新增 `pkg/db/db_init_test.go` 覆盖“旧库迁移”“新库优先”“WAL/SHM 迁移”。

### 1.3 其他清理

- 修正 Makefile 中过期的 `ROOT_PACKAGE`、`EXCLUDE_TESTS`、容器镜像名和失效的 `install.cfssl` 目标。
- `make build` 不再指向不存在的 `cmd/main.go`，改为当前平台的库编译检查。
- 修正 `.golangci.yml` 的 module 前缀。
- 版本工具导出符号从 `OpenIMVersionRegex` / `CompareOpenIMAwareVersionStrings` 改为 AIM 命名。
- 删除对外文档中的上游徽章和错误链接，重写中文 README。

## 2. 残留 `openim` 标识及处理结论

源码中仍有 `openim`，分为三类，不应一律替换：

### 2.1 版权与来源追溯，保留

- 源文件头 `Copyright © 2023 OpenIM`；
- `NOTICE`、`docs/UPSTREAM_PROVENANCE.md`、`docs/upstream/`、`CHANGELOG`。

AGPL-3.0 要求保留版权与来源说明，删除会带来许可证风险。

### 2.2 protobuf 描述符与协议命名空间，暂不单方面改

`third_party/aim-protocol` 的 `.proto` 仍声明：

```proto
package openim.group;
package openim.sdkws;
...
```

生成的 `.pb.go` 内嵌 `rawDesc` 仍包含 `openim.*` 和 `github.com/openimsdk/protocol/...`。实测编译出的宿主二进制仍有 **672** 处 `openim` 字符串（其中 1 处是旧数据库迁移路径 `OpenIM_v3`）。

这部分不是简单字符串替换：

- 修改 `package openim.*` 会改变 protobuf 全限定名和 gRPC 服务路径；
- `.pb.go` 的 `rawDesc` 长度前缀必须与内容严格一致，直接替换会触发 `slice bounds out of range`；
- 必须重新生成 SDK 与 Server 两侧代码并联调，属于协议级变更。

本轮保留该命名空间，避免单方面改动造成 SDK/Server 协议不兼容。建议作为独立任务：统一改为 `aim.*`，同步重生成、跑联合测试后再发布。

### 2.3 测试夹具，保留

`openIM123`、`openIMAdmin` 是当前测试服务端的固定账号/密钥，属于测试数据，不是构建产物。改动会导致现有 harness 失效，除非同步修改 Server 测试环境。

## 3. 多语言绑定现状

### 3.1 已实现并可加载

| 语言/平台 | 产物 | 引入方式 | 验证 |
| --- | --- | --- | --- |
| Go | Go module | `import ".../aim_sdk"` | PASS |
| Android Java/Kotlin | `aim_sdk.aar` | 导入 AAR，实现回调接口 | 需 NDK，未实测 |
| iOS Swift/ObjC | `build/AIMCore.xcframework` | 导入 framework，实现回调协议 | 需 Xcode，未实测 |
| Web JavaScript | `aim.wasm` | 加载 `wasm_exec.js` | 未实测 |
| C / C++ / Qt | `aim_sdk.dll` / `libaim_sdk.so` / `libaim_sdk.dylib` + `aim_sdk.h` | 直接链接 C ABI | Linux PASS |
| C# / .NET | 同上 + `bindings/dotnet/AimSdk` | P/Invoke | Linux .NET 8 PASS |
| Python | 同上 + `bindings/python/aim_sdk.py` | ctypes | Linux PASS |
| Java 桌面 | 同上 + `bindings/java/AimSdk.java` | JNA | Linux JNA 5.14 PASS |
| Node.js / Electron | 同上 + `bindings/nodejs/aim_sdk.js` | koffi | Linux Node 22 PASS |
| Rust | 同上 | `libloading` / `bindgen` | 接口可用，未实测 |

### 3.2 C ABI 层

- `capi/main.go` 用 cgo 导出稳定 C 接口，`capi/aim_sdk.h` 声明函数与回调类型。
- 导出：`aim_sdk_version`、`aim_sdk_free_string`、`aim_sdk_set_event_callback`、`aim_sdk_init`、`aim_sdk_uninit`、`aim_sdk_login`、`aim_sdk_logout`、`aim_sdk_call`、`aim_sdk_get_login_status`、`aim_sdk_get_login_user_id`。
- 事件统一为 JSON：`{"event":"OnRecvNewMessage","data":{...}}`。
- `aim_sdk.Invoke` 按函数名转发到 `aim_sdk` 的公开方法，自动生成的注册表覆盖 124 个导出函数；同步/异步由 `MethodKind` 区分。
- 构建目标：`make build-capi`、`scripts/build-capi.sh`、`scripts/build-capi.ps1`，CI 覆盖 Ubuntu/Windows/macOS。

### 3.3 平台边界

- 桌面原生统一走 C ABI，同一个原生库可被 C/C++/Qt、C#、Python、Java、Node、Rust 加载。
- Android/iOS 继续用 gomobile AAR/XCFramework，原因是移动端生命周期、JNI/ObjC 桥和 C ABI 线程模型不同。
- Web 继续用 WASM；浏览器不能加载原生动态库。

## 4. 验证结果

| 项目 | 结果 |
| --- | --- |
| `go build ./...`（CGO_ENABLED=0） | PASS |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS |
| `go test -tags integration ./msgtest/` | PASS |
| C ABI `libaim_sdk.so` 构建 | PASS（Linux amd64，gcc 11） |
| C 冒烟 | PASS |
| Python ctypes 冒烟 | PASS |
| C# .NET 8 冒烟 | PASS |
| Java JNA 5.14 冒烟 | PASS |
| Node.js koffi 3.5 冒烟 | PASS（Node 22） |
| 未初始化登录错误链路 | PASS（Python/Node 回调收到 `10004`） |
| Windows DLL | 脚本与 CI 已就绪；本机缺 64 位 C 编译器，未本机构建 |
| Android AAR / iOS XCFramework | NOT_TESTED：缺 NDK/gomobile 与 Xcode |
| WASM | NOT_TESTED |

## 5. 结论

- 对外包名、构建产物名、日志名、SQLite 文件名已完成 AIM 化。
- 旧 SQLite 库可无损迁移，覆盖 WAL/SHM。
- 二进制中剩余 `openim` 主要来自 protobuf 描述符，属于协议级命名；协议改名需单独评估兼容性。
- 桌面原生语言已具备“引入同一个 C ABI 库即可调用”的能力；Go/Android/iOS/Web 保留各自原生路径。
