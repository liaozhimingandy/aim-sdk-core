# AIM SDK language bindings

All desktop/native bindings load the same C ABI library produced by
`scripts/build-capi.*`:

| Language | File | Native library |
| --- | --- | --- |
| C / C++ / Qt | `capi/aim_sdk.h` | `aim_sdk.dll` / `libaim_sdk.so` / `libaim_sdk.dylib` |
| Python | `bindings/python/aim_sdk.py` | same |
| C# / .NET | `bindings/dotnet/AimSdk/AimSdk.cs` | same |
| Java | `bindings/java/AimSdk.java` | same + JNA |
| Node.js / Electron | `bindings/nodejs/aim_sdk.js` | same + koffi |
| Rust | C ABI directly (`libloading`/`bindgen`) | same |

Android, iOS and Web use `aim_sdk.aar`, `AIMCore.xcframework` and `aim.wasm`
instead; they do not load the C ABI.

The C ABI library is 30–35 MB because it contains the Go runtime, SQLite,
networking and crypto. It is not a thin shim.
