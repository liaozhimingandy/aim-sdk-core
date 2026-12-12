# AIM SDK C ABI

This package turns the Go `aim_sdk` package into a shared library with a stable
C interface.

```bash
# Linux -> build/libaim_sdk.so
./scripts/build-capi.sh

# Windows -> build/aim_sdk.dll
.\scripts\build-capi.ps1

# macOS -> build/libaim_sdk.dylib
./scripts/build-capi.sh
```

Requirements: `CGO_ENABLED=1` and a 64-bit C compiler. On Windows, 32-bit MinGW
fails with `64-bit mode not compiled in`.

Public header: [`aim_sdk.h`](aim_sdk.h)

- `aim_sdk_init` initializes the SDK and registers all event listeners.
- `aim_sdk_call` is the generic JSON API. Method names are exported Go
  functions such as `GetAllConversationList` and `SendMessage`.
- Event callback payloads look like
  `{"event":"OnRecvNewMessage","data":{...}}`.
- Result callbacks use `code == 0` for success.
- Callback strings are only valid during the callback; copy them if needed.

The generic registry is generated from the Go source:

```bash
go run ./tools/geninvoke
```

`examples/capi/smoke.c` exercises version lookup, a sync method and the error path.
