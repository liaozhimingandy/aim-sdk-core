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
        "C:\Program Files\LLVM\bin\clang.exe"
    )
    $CC = ($candidates | Where-Object { Test-Path $_ } | Select-Object -First 1)
}
if (-not $CC -or -not (Test-Path $CC)) {
    throw "No 64-bit C compiler found. Install LLVM-MinGW or pass -CC <path-to-clang.exe>."
}
$compilerDir = Split-Path -Parent $CC
$env:PATH = "$compilerDir;$env:PATH"
$env:CC = $CC
$env:CGO_ENABLED = "1"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
go build -buildmode=c-shared -o "$OutDir\aim_sdk.dll" ./capi
Copy-Item "capi\aim_sdk.h" "$OutDir\aim_sdk.h" -Force
Write-Host "built $OutDir\aim_sdk.dll"
