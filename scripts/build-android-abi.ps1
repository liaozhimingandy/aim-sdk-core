# Windows 版 Android C ABI 构建脚本。
# 与 scripts/build-android-abi.sh 行为一致，只是把 NDK toolchain 从 linux-x86_64 换成
# windows-x86_64，并把 CC 指向 NDK 提供的 clang wrapper（.cmd）。
# 用法：pwsh -File scripts/build-android-abi.ps1 [-OutDir <dir>]
param(
    [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"

$root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if ([string]::IsNullOrEmpty($OutDir)) {
    $OutDir = Join-Path $root "platforms/android/aim-sdk/src/main/jniLibs"
}

$sdkRoot = $env:ANDROID_HOME
if ([string]::IsNullOrEmpty($sdkRoot)) { $sdkRoot = $env:ANDROID_SDK_ROOT }
if ([string]::IsNullOrEmpty($sdkRoot)) { $sdkRoot = "D:\Program Files\Android\SDK" }

$ndk = $env:ANDROID_NDK_HOME
if ([string]::IsNullOrEmpty($ndk)) { $ndk = Join-Path $sdkRoot "ndk\27.0.12077973" }

$toolchain = Join-Path $ndk "toolchains/llvm/prebuilt/windows-x86_64/bin"
$api = 24
if (-not (Test-Path (Join-Path $toolchain "aarch64-linux-android${api}-clang.cmd"))) {
    throw "Android NDK toolchain not found: $toolchain"
}

Set-Location $root

function Build-Abi {
    param([string]$Abi, [string]$GoArch, [string]$GoArm, [string]$CC)

    $out = Join-Path $OutDir $Abi
    New-Item -ItemType Directory -Force -Path $out | Out-Null
    New-Item -ItemType Directory -Force -Path (Join-Path $root "build/android/$Abi") | Out-Null

    Write-Output "building $Abi (GOARCH=$GoArch$(if($GoArm){" GOARM=$GoArm"}))"

    $env:CGO_ENABLED = "1"
    $env:GOOS = "android"
    $env:GOARCH = $GoArch
    if ($GoArm) { $env:GOARM = $GoArm } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }
    $env:CC = $CC

    Push-Location $root
    try {
        & go build -tags aim_sdk -trimpath -ldflags="-s -w" -buildmode=c-shared `
            -o (Join-Path $out "libaim_sdk.so") ./capi
        if ($LASTEXITCODE -ne 0) { throw "go build for $Abi failed (exit $LASTEXITCODE)" }
    }
    finally {
        Pop-Location
    }

    Copy-Item -LiteralPath (Join-Path $out "libaim_sdk.h") -Destination (Join-Path $root "build/android/$Abi/aim_unified.h") -Force
}

Build-Abi -Abi "arm64-v8a"   -GoArch "arm64" -GoArm ""  -CC (Join-Path $toolchain "aarch64-linux-android${api}-clang.cmd")
Build-Abi -Abi "armeabi-v7a" -GoArch "arm"   -GoArm "7" -CC (Join-Path $toolchain "armv7a-linux-androideabi${api}-clang.cmd")
Build-Abi -Abi "x86_64"      -GoArch "amd64" -GoArm ""  -CC (Join-Path $toolchain "x86_64-linux-android${api}-clang.cmd")

Write-Output "built Android C ABI libraries under $OutDir"