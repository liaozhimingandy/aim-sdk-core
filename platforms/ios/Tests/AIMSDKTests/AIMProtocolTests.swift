import XCTest
@testable import AIMSDK

final class AIMProtocolTests: XCTestCase {
    func testMethodTableMatchesGoProtocol() {
        // 与 Go 侧 bindings/unified/protocol.go 的 MethodNames() 逐项对齐：
        // 数量、首项、末项、去重后数量。新增统一协议方法时两边必须同时更新。
        XCTAssertEqual(AIMProtocol.methods.count, 98)
        XCTAssertEqual(AIMProtocol.methods.first, "client.status")
        XCTAssertEqual(AIMProtocol.methods.last, "rtc.group.mediaState")
        XCTAssertEqual(Set(AIMProtocol.methods).count, AIMProtocol.methods.count)
    }

    func testErrorCodesStable() {
        XCTAssertEqual(AIMErrorCode.notInitialized.rawValue, 4002)
        XCTAssertEqual(AIMErrorCode.notLoggedIn.rawValue, 4003)
        XCTAssertEqual(AIMErrorCode.unknownMethod.rawValue, 4005)
        XCTAssertEqual(AIMErrorCode.groupCallFull.rawValue, 1810)
        XCTAssertEqual(AIMErrorCode.mediaNotConnected.rawValue, 1821)
    }

    func testErrorParsing() throws {
        let err = AIMError.from(json: #"{"code":4005,"kind":"unknown_method","message":"unknown method: x","retryable":false}"#)
        XCTAssertEqual(err.code, 4005)
        XCTAssertEqual(err.kind, "unknown_method")
    }

    func testVersionMethodReportsLinksCoreVersion() {
        XCTAssertEqual(AIMProtocol.sdkVersion, "27.1.0-beta")
        XCTAssertEqual(AIMClient.version(), "v27.1.0-beta")
    }
}
