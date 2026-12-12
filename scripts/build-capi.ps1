# Build the AIM SDK C ABI DLL on Windows.
param(
    [string]$OutDir = "build"
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$env:CGO_ENABLED = "1"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
go build -buildmode=c-shared -o "$OutDir\aim_sdk.dll" ./capi
Copy-Item "capi\aim_sdk.h" "$OutDir\aim_sdk.h" -Force
Write-Host "built $OutDir\aim_sdk.dll"
