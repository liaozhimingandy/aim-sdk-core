// swift-tools-version:5.7
import Foundation
import PackageDescription

// AIM SDK for iOS / macOS。
//
// 结构：
//   - CAIM：C ABI 头（aim_unified.h）+ 链接 libaim_sdk（由 Go Core 以 -buildmode=c-shared 产出）
//   - AIMSDK：Swift 门面（AIMClient + IM/RTC/Group/Event/Lifecycle）
//
// 说明：libaim_sdk 不在 SwiftPM 里重新编译（需要 Go + cgo），构建流程见
// docs/platform/AIM_IOS_SDK.md 与 scripts/build-ios-xcframework.sh。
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
