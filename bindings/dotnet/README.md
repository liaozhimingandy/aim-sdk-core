# .NET binding

`AimSdk/` is a dependency-free class library with P/Invoke declarations.
`Smoke/` is a console smoke test and should not be shipped.

1. Put `aim_sdk.dll` (Windows), `libaim_sdk.so` (Linux) or `libaim_sdk.dylib` (macOS) next to the executable.
2. Reference `AimSdk/AimSdk.csproj`.
3. Use `AimSdk.CallSync`, `AimSdk.Call`, `AimSdk.Login`.

```bash
dotnet build Smoke/Smoke.csproj
LD_LIBRARY_PATH=../../build dotnet run --project Smoke/Smoke.csproj
```
