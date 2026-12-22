// swift-tools-version:5.9
import PackageDescription

// AIM iOS SDK 发布包（由 scripts/build-ios-xcframework.sh 生成，勿手改）。
//
// 结构：
//   AIMCore.xcframework   Go Core 的 C ABI 静态库（device arm64 + simulator arm64/x86_64，含头文件）
//   Sources/CAIM          C 头模块（aim_unified.h + module.modulemap）
//   Sources/AIMSDK        Swift 门面（AIMClient / IM / RTC / Group / Event / Lifecycle）
//
// 注意：这里用 binaryTarget 引用预编译的 XCFramework，
// App 构建时不会重新编译 Go Core（不需要 Go、cgo、Xcode 之外的工具链）。
let package = Package(
    name: "AIMSDK",
    platforms: [
        .iOS(.v16),
    ],
    products: [
        .library(name: "AIMSDK", targets: ["AIMSDK"]),
    ],
    dependencies: [
        .package(url: "https://github.com/livekit/client-sdk-swift.git", exact: "2.9.0"),
    ],
    targets: [
        .binaryTarget(
            name: "AIMCore",
            path: "AIMCore.xcframework"
        ),
        .target(
            name: "CAIM",
            path: "Sources/CAIM"
        ),
        .target(
            name: "AIMSDK",
            dependencies: [
                "CAIM",
                "AIMCore",
                .product(name: "LiveKit", package: "client-sdk-swift"),
            ],
            path: "Sources/AIMSDK"
        ),
    ]
)
