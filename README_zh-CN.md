<h1 align="center" style="border-bottom: none">
    <b>AIM Core SDK</b>
</h1>

<p align="center">
    <a href="./README.md"><b>English</b></a> •
    <a href="./README_zh-CN.md"><b>中文</b></a>
</p>

AIM Core SDK 是 AIM 即时通讯系统的客户端核心库，使用 Go 实现，独立于 AIM Server 仓库维护。

- 当前产品版本：`0.1.0`（见根目录 `AIM_VERSION`）
- Go 模块：`github.com/aim-im/aim-core-sdk/v3`
- Go 版本：1.27（验证使用 go1.27.5）
- 许可证：AGPL-3.0，来源与义务见 `NOTICE`、`docs/LEGAL_AND_LICENSES.md`

## 产物形态

| 产物 | 用途 | 构建方式 |
| --- | --- | --- |
| Go 库 | Windows/Linux/macOS 的 Go 宿主工程 | `go build ./...` |
| `aim_sdk.aar` | Android Java/Kotlin | `make android` |
| `AIMCore.xcframework` | iOS Swift/Objective-C | `make ios` |
| `aim.wasm` | 浏览器 JavaScript | `make build-wasm` |

目前没有 C ABI 动态库，C/C++/C#/Qt/Python 等桌面语言不能直接加载 SDK；需要 Go 边车进程或新增 C 绑定层。详见 `docs/BINDINGS.md`。

## 构建与测试

```powershell
$env:GOFLAGS='-mod=mod'; $env:GOPROXY='off'; $env:GOSUMDB='off'
go build ./...
go vet ./...
go test ./... -count=1
```

完整说明见 `docs/BUILD.md`、`docs/PLATFORM_SUPPORT.md`、`docs/BINDINGS.md`。
