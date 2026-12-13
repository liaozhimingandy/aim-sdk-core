# Build the AIM SDK C ABI DLL on Windows (64-bit).
param(
    [string]$OutDir = "build",
    [string]$CC = ""
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# Resolve a 64-bit MinGW-w64/LLVM-MinGW compiler. The legacy 32-bit
# C:\MinGW\bin\gcc.exe cannot build cgo for windows/amd64.
if (-not $CC) {
    $candidates = @(
        "C:\Tools\llvm-mingw-20261202-ucrt-x86_64\bin\clang.exe",
        "C:\Tools\llvm-mingw\bin\clang.exe",
        "C:\msys64\mingw64\bin\gcc.exe",
        "C:\mingw64\bin\gcc.exe",
        "C:\Program Files\LLVM\bin\clang.exe"
    )
    $CC = ($candidates | Where-Object { Test-Path $_ } | Select-Object -First 1)
    if (-not $CC) {
        $gcc = Get-Command gcc.exe -ErrorAction SilentlyContinue
        if ($gcc) { $CC = $gcc.Source }
    }
}
if (-not $CC -or -not (Test-Path $CC)) {
    throw "No 64-bit C compiler found. Install LLVM-MinGW or pass -CC <path-to-clang.exe>."
}
$target = (& $CC -dumpmachine 2>$null)
if (-not $target -or $target -notmatch '^(x86_64|amd64)') {
    throw "Compiler '$CC' is not a 64-bit target (dumpmachine='$target'). Install LLVM-MinGW or MSYS2 mingw64 GCC."
}
Write-Host "using C compiler: $CC ($target)"
$compilerDir = Split-Path -Parent $CC
$env:PATH = "$compilerDir;$env:PATH"
$env:CC = $CC
$env:CGO_ENABLED = "1"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
go build `
  -tags aim_sdk `
  -trimpath `
  -ldflags="-s -w" `
  -buildmode=c-shared `
  -o "$OutDir\aim_sdk.dll" ./capi
Copy-Item "capi\aim_sdk.h" "$OutDir\aim_sdk.h" -Force
Write-Host "built $OutDir\aim_sdk.dll"
