import XCTest
@testable import AIMSDK

final class AIMProtocolTests: XCTestCase {
    func testMethodTableMatchesGoProtocol() {
        XCTAssertEqual(AIMProtocol.methods.count, 67)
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
}
