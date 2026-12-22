// swift-tools-version:5.7
import Foundation
import PackageDescription

// AIM SDK 的**开发/测试**包清单（macOS 上用 `swift build` / `swift test` 跑单测）。
//
// 结构：
//   - CAIM：C ABI 头（aim_unified.h）+ 链接 libaim_sdk（macOS 宿主 dylib，由 scripts/build-capi.sh 产出）
//   - AIMSDK：Swift 门面（AIMClient + IM/RTC/Group/Event/Lifecycle）
//
// ⚠️ 这不是给 App 用的清单：
//   这里的 linkerSettings 用 unsafeFlags 指到 `build/ios` 下的 **macOS dylib**，
//   只能在同一台 macOS 上 `swift test` 使用，iOS 设备链不上，也不能作为 SwiftPM 依赖被引用。
//   App 集成请使用 `scripts/build-ios-xcframework.sh` 产出的发布包
//   （`dist/aim-sdk-ios-<version>/`，内部是 binaryTarget + AIMCore.xcframework），
//   见 docs/platform/AIM_IOS_SDK.md。
let packageDirectory = URL(fileURLWithPath: #filePath).deletingLastPathComponent().path
let cAbiDirectory = "\(packageDirectory)/../../build/ios"

let package = Package(
    name: "AIMSDK",
    platforms: [.iOS(.v14), .macOS(.v11)],
    products: [
        .library(name: "AIMSDK", targets: ["AIMSDK"]),
    ],
    dependencies: [
        // LiveKit 官方 Swift SDK 负责媒体采集/渲染；Go Core 不碰媒体。
        // 固定版本：Swift 源码按 LiveKit Swift 2.9.0 的公开 API 编译。
        .package(url: "https://github.com/livekit/client-sdk-swift.git", exact: "2.9.0"),
    ],
    targets: [
        .systemLibrary(
            name: "CAIM",
            path: "Sources/CAIM"
        ),
        .target(
            name: "AIMSDK",
            dependencies: [
                "CAIM",
                .product(name: "LiveKit", package: "client-sdk-swift", condition: .when(platforms: [.iOS, .macOS])),
            ],
            path: "Sources/AIMSDK",
            linkerSettings: [
                .unsafeFlags([
                    "-L", cAbiDirectory,
                    "-laim_sdk",
                    "-Xlinker", "-rpath", "-Xlinker", cAbiDirectory,
                ]),
            ]
        ),
        .testTarget(
            name: "AIMSDKTests",
            dependencies: ["AIMSDK"],
            path: "Tests/AIMSDKTests",
            linkerSettings: [
                .unsafeFlags(["-Xlinker", "-rpath", "-Xlinker", cAbiDirectory]),
            ]
        ),
    ]
)
