import XCTest
@testable import MagicPadCore

private func json(_ object: [String: Any]) throws -> Data {
    try JSONSerialization.data(withJSONObject: object)
}

private func maskedFrame(opcode: UInt8 = 1, payload: Data, fin: Bool = true, mask: [UInt8] = [1, 2, 3, 4]) -> Data {
    var frame = Data([((fin ? 0x80 : 0) | opcode)])
    if payload.count < 126 {
        frame.append(0x80 | UInt8(payload.count))
    } else if payload.count <= 65_535 {
        frame.append(0x80 | 126)
        frame.append(UInt8((payload.count >> 8) & 0xff))
        frame.append(UInt8(payload.count & 0xff))
    } else {
        frame.append(0x80 | 127)
        for shift in stride(from: 56, through: 0, by: -8) {
            frame.append(UInt8((UInt64(payload.count) >> UInt64(shift)) & 0xff))
        }
    }
    frame.append(contentsOf: mask)
    frame.append(contentsOf: payload.enumerated().map { $0.element ^ mask[$0.offset % 4] })
    return frame
}

final class ProtocolTests: XCTestCase {
    func testAllValidMessageTypes() throws {
        let messages: [[String: Any]] = [
            ["type": "auth", "token": "abc"],
            ["type": "ping", "ts": 1.5],
            ["type": "move", "dx": 3.0, "dy": -2.0, "dt": 0.016],
            ["type": "click", "button": "left", "count": 2],
            ["type": "dragStart", "button": "right"],
            ["type": "dragStart", "button": "left", "clickState": 1],
            ["type": "dragMove", "dx": 1.0, "dy": 2.0, "dt": 0.02],
            ["type": "dragEnd"],
            ["type": "scrollStart"],
            ["type": "scrollMove", "dx": 1.0, "dy": -2.0],
            ["type": "scrollEnd", "vx": 100.0, "vy": -50.0],
            ["type": "pinch", "direction": "out"],
            ["type": "gesture", "name": "missionControl"],
            ["type": "text", "value": "你好"],
            ["type": "key", "key": "a", "modifiers": ["cmd"]],
            ["type": "settings", "sensitivity": 1.5, "naturalScroll": true, "scrollSpeed": 1.2],
            ["type": "cancel"]
        ]
        for message in messages {
            XCTAssertNoThrow(try ProtocolCodec.decode(json(["v": 1] .merging(message) { _, new in new })))
        }
    }

    func testWrongVersionIsRejected() throws {
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 2, "type": "cancel"]))) { error in
            XCTAssertEqual(error as? ProtocolError, .wrongVersion)
        }
    }

    func testNaNAndInfinityAreRejected() throws {
        XCTAssertThrowsError(try ProtocolCodec.decode(Data(#"{"v":1,"type":"move","dx":NaN,"dy":0,"dt":1}"#.utf8)))
        XCTAssertThrowsError(try ProtocolCodec.decode(Data(#"{"v":1,"type":"move","dx":1e999,"dy":0,"dt":1}"#.utf8)))
    }

    func testDeltaClamping() throws {
        XCTAssertEqual(try ProtocolCodec.decode(json(["v": 1, "type": "move", "dx": 9000.0, "dy": -9000.0, "dt": 1])), .move(dx: 2000, dy: -2000, dt: 1))
        XCTAssertEqual(try ProtocolCodec.decode(json(["v": 1, "type": "scrollEnd", "vx": 90000.0, "vy": -90000.0])), .scrollEnd(vx: 15000, vy: -15000))
    }

    func testTextLengthBoundary() throws {
        XCTAssertNoThrow(try ProtocolCodec.decode(json(["v": 1, "type": "text", "value": String(repeating: "x", count: 512)])))
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "text", "value": String(repeating: "x", count: 513)])))
    }

    func testInvalidKeyAndModifier() throws {
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "key", "key": "not-a-key", "modifiers": []])))
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "key", "key": "a", "modifiers": ["meta"]])))
    }

    func testDragStartOptionalClickState() throws {
        XCTAssertEqual(
            try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left"])),
            .dragStart(button: .left, clickState: nil)
        )
        XCTAssertEqual(
            try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left", "clickState": 1])),
            .dragStart(button: .left, clickState: 1)
        )
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left", "clickState": 0]))) { error in
            XCTAssertEqual(error as? ProtocolError, .outOfRange)
        }
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left", "clickState": 4]))) { error in
            XCTAssertEqual(error as? ProtocolError, .outOfRange)
        }
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left", "clickState": true]))) { error in
            XCTAssertEqual(error as? ProtocolError, .invalidMessage("clickState"))
        }
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left", "clickState": "1"]))) { error in
            XCTAssertEqual(error as? ProtocolError, .invalidMessage("clickState"))
        }
        XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "dragStart", "button": "left", "clickState": 1.5]))) { error in
            XCTAssertEqual(error as? ProtocolError, .invalidMessage("clickState"))
        }
    }

    func testScrollStartHoldDecodingRequiresBoolean() throws {
        XCTAssertEqual(try ProtocolCodec.decode(json(["v": 1, "type": "scrollStart"])), .scrollStart(hold: false))
        XCTAssertEqual(try ProtocolCodec.decode(json(["v": 1, "type": "scrollStart", "hold": true])), .scrollStart(hold: true))
        XCTAssertEqual(try ProtocolCodec.decode(json(["v": 1, "type": "scrollStart", "hold": false])), .scrollStart(hold: false))
        for value: Any in [1, "true"] {
            XCTAssertThrowsError(try ProtocolCodec.decode(json(["v": 1, "type": "scrollStart", "hold": value]))) { error in
                XCTAssertEqual(error as? ProtocolError, .invalidMessage("hold"))
            }
        }
    }
}

final class WebSocketFramingTests: XCTestCase {
    private func request(origin: String? = "http://127.0.0.1:8765", host: String = "127.0.0.1:8765", method: String = "GET") throws -> HTTPRequestHead {
        var text = "\(method) /ws HTTP/1.1\r\nHost: \(host)\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"
        if let origin { text += "Origin: \(origin)\r\n" }
        return try HTTPParser.parse(Data((text + "\r\n").utf8))
    }

    func testValidHTTPUpgradeAndMaskedSingleFrame() throws {
        let parsed = try request()
        XCTAssertEqual(try WebSocketUpgrade.accept(for: parsed, allowedHosts: ["127.0.0.1"]), "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=")
        var parser = WebSocketFrameParser()
        XCTAssertEqual(parser.append(maskedFrame(payload: Data("hello".utf8))), [.text("hello")])
    }

    func testOversizedHTTPHeader() {
        XCTAssertThrowsError(try HTTPParser.parse(Data(repeating: 65, count: HTTPParser.maxHeaderBytes + 1))) { error in
            XCTAssertEqual(error as? HTTPParseError, .tooLarge)
        }
    }

    func testNonGETIsMethodNotAllowed() {
        XCTAssertThrowsError(try request(method: "POST")) { error in
            XCTAssertEqual(error as? HTTPParseError, .methodNotAllowed)
        }
    }

    func testOriginAllowlistRejectsForeignOrigin() throws {
        XCTAssertThrowsError(try WebSocketUpgrade.accept(for: request(origin: "http://evil.example:8765"), allowedHosts: ["127.0.0.1"])) { error in
            XCTAssertEqual(error as? UpgradeError, .forbidden)
        }
    }

    func testOriginRejectsWrongPort() throws {
        XCTAssertThrowsError(try WebSocketUpgrade.accept(for: request(origin: "http://127.0.0.1:9999"), allowedHosts: ["127.0.0.1"])) { error in
            XCTAssertEqual(error as? UpgradeError, .forbidden)
        }
    }

    func testOriginAllowsExactLocalHostAndPort() throws {
        XCTAssertNoThrow(try WebSocketUpgrade.accept(for: request(origin: "http://localhost", host: "localhost"), allowedHosts: ["localhost"], expectedPort: 80))
    }

    func testMultipleCoalescedFramesRegression() {
        var parser = WebSocketFrameParser()
        let chunk = maskedFrame(payload: Data("one".utf8)) + maskedFrame(payload: Data("two".utf8))
        XCTAssertEqual(parser.append(chunk), [.text("one"), .text("two")])
    }

    func testFragmentedContinuationFrames() {
        var parser = WebSocketFrameParser()
        let first = maskedFrame(payload: Data("hel".utf8), fin: false)
        let second = maskedFrame(opcode: 0, payload: Data("lo".utf8))
        XCTAssertEqual(parser.append(first + second), [.text("hello")])
    }

    func testEncoderPayloadOver255RoundTrips() {
        let payload = Data(repeating: 65, count: 300)
        let encoded = WebSocketEncoder.text(String(decoding: payload, as: UTF8.self))
        XCTAssertEqual(encoded[0], 0x81)
        XCTAssertEqual(encoded[1], 126)
        XCTAssertEqual(encoded[2], 1)
        XCTAssertEqual(encoded[3], 44)
        var parser = WebSocketFrameParser()
        XCTAssertEqual(parser.append(maskedFrame(payload: payload)), [.text(String(repeating: "A", count: 300))])
    }

    func testUnmaskedFrameIsProtocolError() {
        var parser = WebSocketFrameParser()
        XCTAssertEqual(parser.append(Data([0x81, 1, 65])), [.protocolError(1002)])
    }

    func testOversizedPayloadIs1009() {
        var parser = WebSocketFrameParser()
        var frame = Data([0x81, 0xff])
        let length = UInt64(16_385)
        for shift in stride(from: 56, through: 0, by: -8) {
            frame.append(UInt8((length >> UInt64(shift)) & 0xff))
        }
        XCTAssertEqual(parser.append(frame), [.messageTooBig])
    }

    func testInvalidUTF8Is1007() {
        var parser = WebSocketFrameParser()
        XCTAssertEqual(parser.append(maskedFrame(payload: Data([0xff]))), [.invalidUTF8])
    }

    func testOneByteClosePayloadIs1002() {
        var parser = WebSocketFrameParser()
        XCTAssertEqual(parser.append(maskedFrame(opcode: 8, payload: Data([1]))), [.protocolError(1002)])
    }

    func testPingPongAndCloseControlFrames() {
        var parser = WebSocketFrameParser()
        let ping = maskedFrame(opcode: 9, payload: Data("p".utf8))
        let pong = maskedFrame(opcode: 10, payload: Data("q".utf8))
        let close = maskedFrame(opcode: 8, payload: Data([0x03, 0xe8]))
        XCTAssertEqual(parser.append(ping + pong + close), [.ping(Data("p".utf8)), .pong(Data("q".utf8)), .close(Data([0x03, 0xe8]))])
    }
}

final class TitlebarDetectorTests: XCTestCase {
    private let frame = CGRect(x: 100, y: 100, width: 800, height: 600)

    func testNativeRolesAndCustomChrome() {
        XCTAssertTrue(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 300), hitRole: "AXTitleBar", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertTrue(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 300), hitRole: "AXStaticText", hitSubrole: nil, ancestorRoles: ["AXToolbar"], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertTrue(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 160), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
    }

    func testChromeFallbackWithNilAccessibilityRoles() {
        XCTAssertTrue(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 150), hitRole: nil, hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: nil, isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 130, y: 118), hitRole: nil, hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: nil, isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 157), hitRole: nil, hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: nil, isFullScreen: false))
    }

    func testRejectedContexts() {
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: true))
        let display = CGRect(x: 0, y: 0, width: 1512, height: 982)
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 20), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: [], windowFrame: display, windowSubrole: "AXStandardWindow", isFullScreen: false, displayBounds: [display]))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: [], windowFrame: nil, windowSubrole: nil, isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXButton", hitSubrole: "AXCloseButton", ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertTrue(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXButton", hitSubrole: nil, ancestorRoles: ["AXToolbar"], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXTextField", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXSearchField", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXComboBox", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: ["AXTextField", "AXToolbar"], windowFrame: frame, windowSubrole: "AXStandardWindow", isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.shouldDragWindow(point: CGPoint(x: 200, y: 120), hitRole: "AXGroup", hitSubrole: nil, ancestorRoles: [], windowFrame: frame, windowSubrole: "AXDesktop", isFullScreen: false))
    }

    func testOffsetSecondaryDisplayDoesNotLookFullscreen() {
        let primary = CGRect(x: 0, y: 0, width: 1728, height: 1117)
        let secondary = CGRect(x: -3440, y: -145, width: 3440, height: 1440)
        let normalWindow = CGRect(x: -2304, y: -90, width: 1965, height: 1353)

        XCTAssertFalse(TitlebarDetector.isFullScreenFrame(normalWindow, displayBounds: [primary, secondary]))
        XCTAssertTrue(TitlebarDetector.shouldDragWindow(
            point: CGPoint(x: -2200, y: -50),
            hitRole: "AXGroup",
            hitSubrole: nil,
            ancestorRoles: [],
            windowFrame: normalWindow,
            windowSubrole: "AXStandardWindow",
            isFullScreen: false,
            displayBounds: [primary, secondary]
        ))
    }

    func testActualFullscreenFramesCoverTheirDisplayEdges() {
        let primary = CGRect(x: 0, y: 0, width: 1728, height: 1117)
        let secondary = CGRect(x: -3440, y: -145, width: 3440, height: 1440)

        XCTAssertTrue(TitlebarDetector.isFullScreenFrame(secondary, displayBounds: [primary, secondary]))
        XCTAssertTrue(TitlebarDetector.isFullScreenFrame(primary, displayBounds: [primary, secondary]))
    }

    func testResizeBorderDetectionAndRejections() {
        // Left, right, top, bottom edges and corners (both slightly inside and slightly outside ±6pt)
        XCTAssertTrue(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 100, y: 300), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: "AXWindow", ancestorRoles: [], isFullScreen: false))
        XCTAssertTrue(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 96, y: 300), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: nil, ancestorRoles: [], isFullScreen: false))
        XCTAssertTrue(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 902, y: 702), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: nil, ancestorRoles: [], isFullScreen: false))
        XCTAssertTrue(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 500, y: 103), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: "AXGroup", ancestorRoles: [], isFullScreen: false))
        // Interior (>6pt from edges) and far outside (>6pt outside) must NOT match
        XCTAssertFalse(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 200, y: 300), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: "AXGroup", ancestorRoles: [], isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 90, y: 300), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: nil, ancestorRoles: [], isFullScreen: false))
        // Scrollbar, fullscreen, and desktop must be rejected
        XCTAssertFalse(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 896, y: 300), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: "AXScrollBar", ancestorRoles: [], isFullScreen: false))
        XCTAssertFalse(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 100, y: 300), windowFrame: frame, windowSubrole: "AXStandardWindow", hitRole: "AXWindow", ancestorRoles: [], isFullScreen: true))
        XCTAssertFalse(TitlebarDetector.isOnResizeBorder(point: CGPoint(x: 100, y: 300), windowFrame: frame, windowSubrole: "AXDesktop", hitRole: "AXDesktop", ancestorRoles: [], isFullScreen: false))
    }

    func testDraggableCursorShortCircuitsToLeftMouseDragTarget() {
        struct AlwaysDraggableCursor: CursorDetecting {
            func isDraggableSystemCursor() -> Bool { true }
        }
        let detector = AXTitlebarDetector(cursorDetector: AlwaysDraggableCursor())
        let target = detector.draggableWindowTarget(at: CGPoint(x: -9999, y: -9999))
        XCTAssertNotNil(target)
        XCTAssertNil(target?.axWindow)
    }

    func testSystemCursorDetectorMatchesResizeAndGrabCursorsOnly() {
        let detector = SystemCursorDetector()
        XCTAssertTrue(detector.matches(.openHand))
        XCTAssertTrue(detector.matches(.closedHand))
        XCTAssertTrue(detector.matches(.resizeLeftRight))
        XCTAssertTrue(detector.matches(.resizeUpDown))
        if #available(macOS 15.0, *) {
            XCTAssertTrue(detector.matches(.columnResize(directions: .left)))
            XCTAssertTrue(detector.matches(.rowResize(directions: .down)))
            XCTAssertTrue(detector.matches(.frameResize(position: .topLeft, directions: .all)))
        }
        XCTAssertFalse(detector.matches(.arrow))
        XCTAssertFalse(detector.matches(.iBeam))
        XCTAssertFalse(detector.matches(.pointingHand))
    }

    func testSelectableTextTargetHelper() {
        XCTAssertTrue(TitlebarDetector.isSelectableTextTarget(hitRole: "AXTextField", ancestorRoles: [], isEnabled: true, hasSelectableTextRange: false))
        XCTAssertTrue(TitlebarDetector.isSelectableTextTarget(hitRole: "AXSearchField", ancestorRoles: [], isEnabled: nil, hasSelectableTextRange: false))
        XCTAssertTrue(TitlebarDetector.isSelectableTextTarget(hitRole: nil, ancestorRoles: ["AXTextArea"], isEnabled: true, hasSelectableTextRange: false))
        XCTAssertFalse(TitlebarDetector.isSelectableTextTarget(hitRole: "AXTextField", ancestorRoles: [], isEnabled: false, hasSelectableTextRange: false))
        XCTAssertTrue(TitlebarDetector.isSelectableTextTarget(hitRole: "AXStaticText", ancestorRoles: [], isEnabled: true, hasSelectableTextRange: true))
        XCTAssertFalse(TitlebarDetector.isSelectableTextTarget(hitRole: "AXStaticText", ancestorRoles: [], isEnabled: true, hasSelectableTextRange: false))
    }
}

final class ScrollGestureRouterTests: XCTestCase {
    func testTitlebarRoutesDragWithoutScroll() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: true), .startWindowDrag)
        guard case let .windowDragMove(dx, dy, dt) = router.scrollMove(now: start.addingTimeInterval(0.02), dx: 3, dy: -4) else {
            return XCTFail("expected window drag move")
        }
        XCTAssertEqual(dx, 3)
        XCTAssertEqual(dy, -4)
        XCTAssertEqual(dt, 0.02, accuracy: 0.0001)
        XCTAssertEqual(router.scrollEnd(vx: 500, vy: 500), .endWindowDrag)
        XCTAssertEqual(router.state, .inactive)
    }

    func testNonTitlebarRoutesScrollAndSupportsResetAndConflictGuard() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        XCTAssertEqual(router.scrollMove(now: start.addingTimeInterval(0.02), dx: 3, dy: -4), .scrollMove(dx: 3, dy: -4))
        XCTAssertEqual(router.scrollEnd(vx: 500, vy: 500), .endScroll(vx: 500, vy: 500))
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: true, isOverTitlebar: true), .startScroll)
        router.reset()
        XCTAssertEqual(router.state, .inactive)
        XCTAssertEqual(router.scrollMove(now: start, dx: 1, dy: 1), .none)
    }

    func testVerticalTiltsStayLockedAndEndVelocityZeroesHorizontalAxis() {
        for degrees in [5.0, 10.0, 15.0] {
            var router = ScrollGestureRouter()
            let start = Date(timeIntervalSince1970: 100)
            XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
            let dx = 5 * tan(degrees * Double.pi / 180)
            for index in 0..<5 {
                let route = router.scrollMove(now: start.addingTimeInterval(Double(index + 1) * 0.02), dx: dx, dy: 5)
                if index >= 2 {
                    guard case let .scrollMove(actualDX, _) = route else {
                        return XCTFail("expected scroll move for \(degrees)° tilt")
                    }
                    XCTAssertEqual(actualDX, 0, accuracy: 0.0001)
                }
            }
            XCTAssertEqual(router.scrollEnd(vx: 80, vy: 120), .endScroll(vx: 0, vy: 120))
        }
    }

    func testSustainedThirtyDegreeTurnUnlocksAfterTwoReports() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        _ = router.scrollMove(now: start.addingTimeInterval(0.02), dx: 0, dy: 14)

        let firstTurn = router.scrollMove(now: start.addingTimeInterval(0.04), dx: 10, dy: 0)
        guard case let .scrollMove(firstDX, _) = firstTurn else { return XCTFail("expected first turn report") }
        XCTAssertEqual(firstDX, 0, accuracy: 0.0001)

        let secondTurn = router.scrollMove(now: start.addingTimeInterval(0.06), dx: 10, dy: 0)
        guard case let .scrollMove(secondDX, secondDY) = secondTurn else { return XCTFail("expected second turn report") }
        XCTAssertEqual(secondDX, 10, accuracy: 0.0001)
        XCTAssertEqual(secondDY, 0, accuracy: 0.0001)
    }

    func testHorizontalLockIsMirrored() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        for index in 0..<4 {
            let route = router.scrollMove(now: start.addingTimeInterval(Double(index + 1) * 0.02), dx: 5, dy: 0.4)
            if index >= 2 {
                guard case let .scrollMove(_, actualDY) = route else { return XCTFail("expected scroll move") }
                XCTAssertEqual(actualDY, 0, accuracy: 0.0001)
            }
        }
        XCTAssertEqual(router.scrollEnd(vx: 120, vy: 80), .endScroll(vx: 120, vy: 0))
    }

    func testDiagonalInitialMovementRemainsFree() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        XCTAssertEqual(router.scrollMove(now: start.addingTimeInterval(0.02), dx: 10, dy: 10), .scrollMove(dx: 10, dy: 10))
        XCTAssertEqual(router.scrollEnd(vx: 100, vy: 100), .endScroll(vx: 100, vy: 100))
    }

    func testWindowDraggingNeverLocksEitherAxis() {
        let start = Date(timeIntervalSince1970: 100)
        var vertical = ScrollGestureRouter()
        XCTAssertEqual(vertical.scrollStart(now: start, activeDrag: false, isOverTitlebar: true), .startWindowDrag)
        let verticalDeltas = [(dx: 0.0, dy: 10.0), (dx: 1.76, dy: 10.0), (dx: 1.76, dy: 10.0)]
        for (index, delta) in verticalDeltas.enumerated() {
            let route = vertical.scrollMove(now: start.addingTimeInterval(Double(index + 1) * 0.02), dx: delta.dx, dy: delta.dy)
            guard case let .windowDragMove(actualDX, actualDY, _) = route else { return XCTFail("expected vertical window drag move") }
            XCTAssertEqual(actualDY, delta.dy)
            XCTAssertEqual(actualDX, delta.dx)
        }

        var horizontal = ScrollGestureRouter()
        XCTAssertEqual(horizontal.scrollStart(now: start, activeDrag: false, isOverTitlebar: true), .startWindowDrag)
        let horizontalDeltas = [(dx: 10.0, dy: 0.0), (dx: 10.0, dy: 1.76), (dx: 10.0, dy: 1.76)]
        for (index, delta) in horizontalDeltas.enumerated() {
            let route = horizontal.scrollMove(now: start.addingTimeInterval(Double(index + 1) * 0.02), dx: delta.dx, dy: delta.dy)
            guard case let .windowDragMove(actualDX, actualDY, _) = route else { return XCTFail("expected horizontal window drag move") }
            XCTAssertEqual(actualDX, delta.dx)
            XCTAssertEqual(actualDY, delta.dy)
        }
    }

    func testWallClockRollbackRebasesScrollWindowCleanly() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        // Acquire vertical lock first.
        _ = router.scrollMove(now: start.addingTimeInterval(0.02), dx: 0, dy: 20)
        // Wall clock steps backward by 5s, followed by a clear horizontal turn -> must still unlock in 2 frames.
        let rolledBack = start.addingTimeInterval(-5.0)
        XCTAssertEqual(router.scrollMove(now: rolledBack, dx: 12, dy: 0), .scrollMove(dx: 0, dy: 0))
        XCTAssertEqual(router.scrollMove(now: rolledBack.addingTimeInterval(0.02), dx: 12, dy: 0), .scrollMove(dx: 12, dy: 0))
        XCTAssertEqual(router.scrollEnd(vx: 150, vy: 0), .endScroll(vx: 150, vy: 0))
    }

    func testTextSelectionBypassesContinuationAndHasNoAxisLock() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.1), vx: 0, vy: 0), .endScroll(vx: 0, vy: 0))
        XCTAssertEqual(router.scrollStart(now: start.addingTimeInterval(0.2), activeDrag: false, isOverTitlebar: false, isTextSelect: true), .startTextSelect)
        guard case let .textSelectMove(dx, dy, dt) = router.scrollMove(now: start.addingTimeInterval(0.22), dx: 4, dy: 8) else {
            return XCTFail("expected text selection move")
        }
        XCTAssertEqual(dx, 4)
        XCTAssertEqual(dy, 8)
        XCTAssertEqual(dt, 0.02, accuracy: 0.0001)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.24), vx: 0, vy: 0), .endTextSelect)
        XCTAssertEqual(router.state, .inactive)
    }

    func testScrollContinuationForcesScrollingOverTitlebarUntilActivityOrTimeout() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 100)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.2), vx: 100, vy: 50), .endScroll(vx: 100, vy: 50))
        XCTAssertTrue(router.isInScrollContinuation(now: start.addingTimeInterval(0.7)))
        XCTAssertEqual(router.scrollStart(now: start.addingTimeInterval(0.3), activeDrag: false, isOverTitlebar: true), .startScroll)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.31), vx: 0, vy: 0), .endScroll(vx: 0, vy: 0))

        router.notePointerActivity()
        XCTAssertFalse(router.isInScrollContinuation(now: start.addingTimeInterval(0.4)))
        XCTAssertEqual(router.scrollStart(now: start.addingTimeInterval(0.4), activeDrag: false, isOverTitlebar: true), .startWindowDrag)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.41), vx: 0, vy: 0), .endWindowDrag)

        XCTAssertEqual(router.scrollStart(now: start.addingTimeInterval(1.2), activeDrag: false, isOverTitlebar: true), .startWindowDrag)
    }

    func testScrollContinuationSurvivesCancelResetUntilTimeoutOrPointerActivity() {
        var router = ScrollGestureRouter()
        let start = Date(timeIntervalSince1970: 200)
        XCTAssertEqual(router.scrollStart(now: start, activeDrag: false, isOverTitlebar: false), .startScroll)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.2), vx: 0, vy: 120), .endScroll(vx: 0, vy: 120))
        // Kindle sends a momentum-cancel message (releaseAll) at the start of the next scroll swipe.
        router.reset(preserveScrollContinuation: true)
        XCTAssertTrue(router.isInScrollContinuation(now: start.addingTimeInterval(0.35)))
        XCTAssertEqual(router.scrollStart(now: start.addingTimeInterval(0.35), activeDrag: false, isOverTitlebar: true), .startScroll)
        XCTAssertEqual(router.scrollEnd(now: start.addingTimeInterval(0.4), vx: 0, vy: 0), .endScroll(vx: 0, vy: 0))
        router.reset(preserveScrollContinuation: true)
        // After timeout (>0.7s), titlebar drag is allowed again.
        XCTAssertFalse(router.isInScrollContinuation(now: start.addingTimeInterval(1.2)))
        XCTAssertEqual(router.scrollStart(now: start.addingTimeInterval(1.2), activeDrag: false, isOverTitlebar: true), .startWindowDrag)
    }

    func testInputEngineSkipsTitlebarProbeAcrossReleaseAllScrollContinuation() {
        final class SpyDetector: TitlebarDetecting, @unchecked Sendable {
            let lock = NSLock()
            var probeCount = 0
            func isOverDraggableTitlebar(at point: CGPoint) -> Bool {
                lock.withLock { probeCount += 1 }
                return false
            }
            func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget? {
                lock.withLock { probeCount += 1 }
                return nil
            }
        }
        let detector = SpyDetector()
        let clockLock = NSLock()
        var currentTime = Date(timeIntervalSince1970: 500)
        let engine = CGInputEngine(titlebarDetector: detector, now: { clockLock.withLock { currentTime } })

        engine.scrollStart()
        clockLock.withLock { currentTime = currentTime.addingTimeInterval(0.1) }
        engine.scrollEnd(vx: 0, vy: 100)
        // Simulate Kindle's momentum-cancel before next scroll swipe within 0.7s.
        clockLock.withLock { currentTime = currentTime.addingTimeInterval(0.2) }
        engine.releaseAll()
        let probesBeforeContinuation = detector.lock.withLock { detector.probeCount }
        engine.scrollStart()
        engine.scrollEnd(vx: 0, vy: 0)
        engine.releaseAll()
        let probesAfterContinuation = detector.lock.withLock { detector.probeCount }
        XCTAssertEqual(probesAfterContinuation, probesBeforeContinuation)
    }

    @MainActor
    func testAXTitlebarDetectorDispatchesTextSelectionCursorAndRespectsAllowWindowDrag() {
        struct StubCursor: CursorDetecting {
            let drag: Bool
            let text: Bool
            func isDraggableSystemCursor() -> Bool { drag }
            func isTextSelectionCursor() -> Bool { text }
        }
        let textDetector = AXTitlebarDetector(cursorDetector: StubCursor(drag: false, text: true))
        if case .textSelect = textDetector.resolveScrollTarget(at: CGPoint(x: 100, y: 100), hold: true, allowWindowDrag: false) {
            // Expected dynamic dispatch through CursorDetecting protocol requirement.
        } else {
            XCTFail("Expected .textSelect via CursorDetecting dynamic dispatch")
        }

        let dragCursorDetector = AXTitlebarDetector(cursorDetector: StubCursor(drag: true, text: false))
        if case .windowDrag = dragCursorDetector.resolveScrollTarget(at: CGPoint(x: 100, y: 100), hold: true, allowWindowDrag: false) {
            XCTFail("Expected allowWindowDrag=false to block draggable system cursor even when hold=true")
        }

        _ = NSApplication.shared
        let systemDetector = SystemCursorDetector()
        XCTAssertTrue(systemDetector.matchesTextCursor(.iBeam))
        XCTAssertTrue(systemDetector.matchesTextCursor(.iBeamCursorForVerticalLayout))
        XCTAssertFalse(systemDetector.matchesTextCursor(.arrow))
        XCTAssertFalse(systemDetector.matchesTextCursor(.openHand))
        // Simulate WindowServer's single-rep NSCursor.currentSystem bitmap for Retina I-beam.
        if let singleRep = NSCursor.iBeam.image.representations.first(where: { $0.pixelsWide == 46 }) ?? NSCursor.iBeam.image.representations.first {
            let singleImage = NSImage(size: NSCursor.iBeam.image.size)
            singleImage.addRepresentation(singleRep)
            let singleCursor = NSCursor(image: singleImage, hotSpot: NSCursor.iBeam.hotSpot)
            XCTAssertTrue(systemDetector.matchesTextCursor(singleCursor))
        }
    }

    func testInputEngineTextSelectionEmitsLeftDragLifecycleAndReleaseAllCleanup() {
        struct AlwaysTextTarget: TitlebarDetecting {
            func isOverDraggableTitlebar(at point: CGPoint) -> Bool { false }
            func resolveScrollTarget(at point: CGPoint, hold: Bool, allowWindowDrag: Bool) -> ScrollTarget {
                hold ? .textSelect : .scroll
            }
        }
        final class EventRecorder: @unchecked Sendable {
            let lock = NSLock()
            var events = [(type: CGEventType, clickState: Int64)]()
            func record(_ event: CGEvent) {
                lock.withLock {
                    events.append((event.type, event.getIntegerValueField(.mouseEventClickState)))
                }
            }
            func snapshot() -> [(type: CGEventType, clickState: Int64)] {
                lock.withLock { events }
            }
            func clear() {
                lock.withLock { events.removeAll() }
            }
        }

        let recorder = EventRecorder()
        let clockLock = NSLock()
        var currentTime = Date(timeIntervalSince1970: 700)
        let engine = CGInputEngine(
            titlebarDetector: AlwaysTextTarget(),
            now: { clockLock.withLock { currentTime } },
            cursorLocation: { CGPoint(x: 300, y: 300) },
            eventPoster: { recorder.record($0) }
        )

        // Normal lifecycle: hold start -> drag move -> scrollEnd posts leftDown(1), leftDragged, leftUp(1).
        engine.scrollStart(hold: true)
        clockLock.withLock { currentTime = currentTime.addingTimeInterval(0.02) }
        engine.scrollMove(dx: 12, dy: 0)
        clockLock.withLock { currentTime = currentTime.addingTimeInterval(0.02) }
        engine.scrollEnd(vx: 200, vy: 0)
        engine.releaseAll() // flushes queue cleanly without double-up
        let normalEvents = recorder.snapshot()
        XCTAssertEqual(normalEvents.map(\.type), [.leftMouseDown, .leftMouseDragged, .leftMouseUp])
        XCTAssertEqual(normalEvents.first?.clickState, 1)
        XCTAssertEqual(normalEvents.last?.clickState, 1)

        // Forced cleanup: hold start -> releaseAll (cancel/disconnect) must still emit leftMouseUp(1).
        recorder.clear()
        clockLock.withLock { currentTime = currentTime.addingTimeInterval(0.1) }
        engine.scrollStart(hold: true)
        engine.releaseAll()
        let cancelledEvents = recorder.snapshot()
        XCTAssertEqual(cancelledEvents.map(\.type), [.leftMouseDown, .leftMouseUp])
        XCTAssertEqual(cancelledEvents.last?.clickState, 1)
    }
}

final class DisplayGeometryTests: XCTestCase {
    func testLShapedAndOffsetGapsClampToNearestDisplay() {
        let left = CGRect(x: -300, y: 0, width: 300, height: 200)
        let upper = CGRect(x: 0, y: 100, width: 300, height: 200)
        XCTAssertEqual(DisplayGeometry.clampToDisplays(CGPoint(x: -20, y: 250), displays: [left, upper]), CGPoint(x: 0, y: 250))
        XCTAssertEqual(DisplayGeometry.clampToDisplays(CGPoint(x: 150, y: 50), displays: [left, upper]), CGPoint(x: 150, y: 100))
    }

    func testInteriorPointIsUnchanged() {
        let display = CGRect(x: 10, y: 20, width: 100, height: 80)
        let point = CGPoint(x: 50, y: 60)
        XCTAssertEqual(DisplayGeometry.clampToDisplays(point, displays: [display]), point)
    }

    func testAccelerationCurveIsMonotonic() {
        var previous = 0.0
        for speed in stride(from: 1.0, through: 2200.0, by: 25.0) {
            var physics = PointerPhysics()
            let output = physics.apply(dx: speed, dy: 0, dt: 1, sensitivity: 1.3).x
            XCTAssertGreaterThanOrEqual(output, previous)
            previous = output
        }
    }

    func testSubpixelRemainderAccumulationAndReset() {
        var physics = PointerPhysics()
        var total = 0.0
        for _ in 0..<5 { total += physics.apply(dx: 0.4, dy: 0, dt: 1, sensitivity: 1.3).x }
        XCTAssertGreaterThan(total, 0)
        physics.reset()
        XCTAssertEqual(physics.apply(dx: 0, dy: 0, dt: 1).x, 0)
    }

    func testPointerPhysicsResetsStaleSpeedAcrossStrokes() {
        var physics = PointerPhysics()
        let start = Date(timeIntervalSince1970: 100)

        physics.resetIfStale(now: start)
        _ = physics.apply(dx: 220, dy: 0, dt: 0.1)

        physics.resetIfStale(now: start.addingTimeInterval(0.1))
        let slow = physics.apply(dx: 10, dy: 0, dt: 0.1, sensitivity: 1.3)

        XCTAssertEqual(slow.x, 9, accuracy: 1)
        XCTAssertLessThan(physics.remX, 1)
    }

    func testPointerPhysicsResetClearsSpeedAcrossScrollBoundaries() {
        var physics = PointerPhysics()
        _ = physics.apply(dx: 220, dy: 0, dt: 0.01, sensitivity: 1.3)
        physics.reset()
        let firstMoveAfterScroll = physics.apply(dx: 10, dy: 0, dt: 0.1, sensitivity: 1.3)
        XCTAssertEqual(firstMoveAfterScroll.x, 9, accuracy: 1)
        XCTAssertLessThan(physics.remX, 1)
    }

    func testPointerPhysicsResetsOnWallClockRollback() {
        var physics = PointerPhysics()
        let start = Date(timeIntervalSince1970: 200)

        physics.resetIfStale(now: start)
        _ = physics.apply(dx: 220, dy: 0, dt: 0.1)

        physics.resetIfStale(now: start.addingTimeInterval(-0.01))
        let slow = physics.apply(dx: 10, dy: 0, dt: 0.1, sensitivity: 1.3)

        XCTAssertEqual(slow.x, 9, accuracy: 1)
    }

    func testPointerPhysicsPreservesRapidFrameContinuity() {
        var physics = PointerPhysics()
        let start = Date(timeIntervalSince1970: 300)

        physics.resetIfStale(now: start)
        _ = physics.apply(dx: 220, dy: 0, dt: 0.1)
        physics.resetIfStale(now: start.addingTimeInterval(0.04))
        let continued = physics.apply(dx: 10, dy: 0, dt: 0.1, sensitivity: 1.3)

        XCTAssertGreaterThan(continued.x, 20)
    }

    func testPointerPhysicsPreservesSubpixelRemainderAcrossStaleGap() {
        var physics = PointerPhysics()
        let start = Date(timeIntervalSince1970: 400)

        physics.resetIfStale(now: start)
        let first = physics.apply(dx: 0.6, dy: 0, dt: 0.1, sensitivity: 1.3)
        XCTAssertEqual(first.x, 0)
        XCTAssertGreaterThan(physics.remX, 0.5)

        // An 81ms pause clears stale speed but preserves accumulated subpixel remainder.
        physics.resetIfStale(now: start.addingTimeInterval(0.081))
        let second = physics.apply(dx: 0.6, dy: 0, dt: 0.081, sensitivity: 1.3)
        XCTAssertEqual(second.x, 1)
    }
}

final class PowerAndUSBTests: XCTestCase {
    func testSleepDarkWakeAndDisplayWakeTransitions() {
        var gate = ServerPowerGate()
        XCTAssertFalse(gate.isSleeping)
        XCTAssertTrue(gate.handleWillSleep())
        XCTAssertTrue(gate.isSleeping)
        XCTAssertFalse(gate.handleWillSleep())
        XCTAssertFalse(gate.handleDidWake(anyDisplayAwake: false))
        XCTAssertTrue(gate.isSleeping)
        XCTAssertTrue(gate.handleDidWake(anyDisplayAwake: true))
        XCTAssertFalse(gate.isSleeping)
        XCTAssertFalse(gate.handleScreensDidWake())
        XCTAssertTrue(gate.handleWillSleep())
        XCTAssertTrue(gate.handleScreensDidWake())
        XCTAssertFalse(gate.isSleeping)
        XCTAssertFalse(gate.handleDidWake(anyDisplayAwake: true))
    }

    func testNudgesRequireUSBInterfaceAndClientCooldown() {
        var interfaces: [NetworkInterfaceInfo] = []
        var time: TimeInterval = 100
        var sent = 0
        let nudger = USBLinkNudger(interfaces: { interfaces }, now: { time }, send: { sent += 1 })
        nudger.nudge()
        nudger.clientAuthenticated(remoteAddress: "10.0.0.2")
        XCTAssertEqual(sent, 0)
        interfaces = [NetworkInterfaceInfo(name: "usb", address: "192.168.15.201")]
        nudger.clientAuthenticated(remoteAddress: "192.168.15.244")
        nudger.clientAuthenticated(remoteAddress: "::ffff:192.168.15.244")
        nudger.clientAuthenticated(remoteAddress: "192.168.15.244%en7")
        XCTAssertEqual(sent, 0)
        nudger.clientAuthenticated(remoteAddress: "10.0.0.2")
        XCTAssertEqual(sent, 1)
        time += 29.99
        nudger.clientAuthenticated(remoteAddress: "2001:db8::1")
        XCTAssertEqual(sent, 1)
        time += 0.01
        nudger.clientAuthenticated(remoteAddress: "2001:db8::1")
        XCTAssertEqual(sent, 2)
        nudger.nudge()
        XCTAssertEqual(sent, 3)
    }
}

final class SessionLeaseTests: XCTestCase {
    final class MockInput: InputInjecting, @unchecked Sendable {
        private let lock = NSLock()
        var accessibility = true
        var releases = 0
        var lastDragClickState: Int?
        func isAccessibilityGranted(prompt: Bool) -> Bool { lock.withLock { accessibility } }
        func move(dx: Double, dy: Double, dt: Double) {}
        func click(button: MouseButton, count: Int) {}
        func dragStart(button: MouseButton?, clickState: Int?) { lock.withLock { lastDragClickState = clickState } }
        func recordedDragClickState() -> Int? { lock.withLock { lastDragClickState } }
        func dragMove(dx: Double, dy: Double, dt: Double) {}
        func dragEnd() {}
        func scrollStart() {}
        func scrollMove(dx: Double, dy: Double) {}
        func scrollEnd(vx: Double, vy: Double) {}
        func pinch(direction: PinchDirection) {}
        func gesture(_ name: GestureName) {}
        func text(_ value: String) {}
        func key(name: String, modifiers: [KeyModifier]) {}
        func updateSettings(sensitivity: Double?, naturalScroll: Bool?, scrollSpeed: Double?) {}
        func releaseAll() { lock.withLock { releases += 1 } }
        func releaseCount() -> Int { lock.withLock { releases } }
        func setAccessibility(_ value: Bool) { lock.withLock { accessibility = value } }
    }

    final class Client: SessionController.Client, @unchecked Sendable {
        private let lock = NSLock()
        private(set) var messages = [ServerMessage]()
        private(set) var closed = false
        func send(_ message: ServerMessage) { lock.withLock { messages.append(message) } }
        func close() { lock.withLock { closed = true } }
        func contains(_ predicate: (ServerMessage) -> Bool) -> Bool { lock.withLock { messages.contains(where: predicate) } }
        func isClosed() -> Bool { lock.withLock { closed } }
    }

    private func waitForSession() { usleep(80_000) }

    func testAuthSuccessAndFailure() {
        let input = MockInput()
        let session = SessionController(token: "abc", input: input)
        let good = Client()
        let bad = Client()
        session.receive(good, message: .auth(token: "abc"))
        session.receive(bad, message: .auth(token: "wrong"))
        waitForSession()
        XCTAssertTrue(good.contains { if case .authOk = $0 { return true }; return false })
        XCTAssertTrue(bad.contains { if case .authError = $0 { return true }; return false })
        XCTAssertTrue(bad.isClosed())
    }

    func testSingleControllerTakeoverReplacesPreviousHolder() {
        let input = MockInput()
        let session = SessionController(token: "abc", input: input)
        let first = Client()
        let second = Client()
        session.receive(first, message: .auth(token: "abc"))
        session.receive(second, message: .auth(token: "abc"))
        waitForSession()
        XCTAssertTrue(first.contains { if case .replaced = $0 { return true }; return false })
        XCTAssertTrue(first.isClosed())
    }

    func testDisconnectAndCancelReleaseAll() {
        let input = MockInput()
        let session = SessionController(token: "abc", input: input)
        let client = Client()
        session.receive(client, message: .auth(token: "abc"))
        session.receive(client, message: .cancel)
        session.disconnect(client)
        waitForSession()
        XCTAssertGreaterThanOrEqual(input.releaseCount(), 2)
    }

    func testSleepDisconnectReleasesAndSuspendsAuthentication() {
        final class Snapshots: @unchecked Sendable {
            let lock = NSLock()
            var values: [SessionSnapshot] = []
            func append(_ value: SessionSnapshot) { lock.withLock { values.append(value) } }
            func last() -> SessionSnapshot? { lock.withLock { values.last } }
        }
        let snapshots = Snapshots()
        let input = MockInput()
        let session = SessionController(token: "abc", input: input, onStateChange: { snapshots.append($0) })
        let client = Client()
        session.receive(client, message: .auth(token: "abc"))
        waitForSession()
        XCTAssertEqual(snapshots.last()?.connected, true)
        session.disconnectCurrent()
        XCTAssertEqual(snapshots.last()?.connected, false)
        XCTAssertTrue(client.isClosed())
        XCTAssertGreaterThanOrEqual(input.releaseCount(), 1)
        let pending = Client()
        session.receive(pending, message: .auth(token: "abc"))
        waitForSession()
        XCTAssertTrue(pending.isClosed())
        XCTAssertEqual(snapshots.last()?.connected, false)
        session.resume()
        let resumed = Client()
        session.receive(resumed, message: .auth(token: "abc"))
        waitForSession()
        XCTAssertEqual(snapshots.last()?.connected, true)
    }

    func testAccessibilityRevocationAndRestorationNotifyClient() {
        let input = MockInput()
        let session = SessionController(token: "abc", input: input)
        let client = Client()
        session.receive(client, message: .auth(token: "abc"))
        waitForSession()
        input.setAccessibility(false)
        session.heartbeat()
        waitForSession()
        XCTAssertTrue(client.contains { if case .status(false, _) = $0 { return true }; return false })
        input.setAccessibility(true)
        session.heartbeat()
        waitForSession()
        XCTAssertTrue(client.contains { if case .status(true, nil) = $0 { return true }; return false })
    }

    func testHeartbeatDeadPeerReleasesAndClosesClient() {
        let input = MockInput()
        var now = Date(timeIntervalSince1970: 100)
        let session = SessionController(token: "abc", input: input, now: { now })
        let client = Client()
        session.receive(client, message: .auth(token: "abc"))
        waitForSession()
        now = Date(timeIntervalSince1970: 113)
        session.heartbeat()
        waitForSession()
        XCTAssertTrue(client.isClosed())
        XCTAssertGreaterThanOrEqual(input.releaseCount(), 1)
    }

    func testDragStartExplicitClickStateIsForwarded() {
        let input = MockInput()
        let session = SessionController(token: "abc", input: input)
        let client = Client()
        session.receive(client, message: .auth(token: "abc"))
        session.receive(client, message: .dragStart(button: .left, clickState: 1))
        waitForSession()
        XCTAssertEqual(input.recordedDragClickState(), 1)
    }

}

final class TelemetryParserTests: XCTestCase {
    func testParsesLimitsAndTokens() throws {
        let limits = Data(#"{"accounts":[{"limits":{"windows":[{"kind":"session","label":"Session","usedPercent":88},{"kind":"weekly","label":"Weekly","remainingPercent":4},{"kind":"other","label":"Claude and GPT weekly","usedPercent":10}]}}]}"#.utf8)
        XCTAssertEqual(T3CLIParser.parseLimits(limits).map(\.label), ["WK", "5H", "CG-WK"])
        XCTAssertEqual(T3CLIParser.parseLimits(limits).map(\.remainingPercent), [4, 12, 90])
        let tokens = Data(#"{"buckets":[{"model":"vendor/deepseek-flash","totals":{"uncachedInputTokens":100,"cachedInputTokens":200,"cacheCreationTokens":300,"outputTokens":400},"costUsd":1.25},{"model":"deepseek-flash","totals":{"outputTokens":100},"costUsd":0.25}]}"#.utf8)
        let parsed = T3CLIParser.parseTokens(tokens)
        XCTAssertEqual(parsed.todayCostUsd, 1.5)
        XCTAssertEqual(parsed.topModels.first?.name, "DS-FLASH")
        XCTAssertEqual(parsed.topModels.first?.totalTokens, 1100)
    }

    func testParsesAndSummarizesThreads() throws {
        let data = Data(#"[{"threadId":"a","status":"waiting","title":"Need approval"},{"threadId":"a","status":"running","title":"duplicate"},{"threadId":"b","status":"failed","settled":true},{"threadId":"c","status":"queued","title":"Build"}]"#.utf8)
        let entries = T3CLIParser.parseThreads(data)
        XCTAssertEqual(entries.count, 3)
        let summary = T3CLIParser.summarizeThreads(entries)
        XCTAssertEqual(summary.waiting, 1)
        XCTAssertEqual(summary.running, 1)
        XCTAssertEqual(summary.failed, 0)
        XCTAssertEqual(summary.waitingTitle, "NEED APPROVAL")
    }

    func testServerMessageTelemetryEncodingAndOmittingNilT3() throws {
        let sys = SystemMetrics(cpuPercent: 35, memPercent: 82, memUsedGB: 13.1, memTotalGB: 16.0, swapUsedGB: 4.5, diskPercent: 91, diskFreeGB: 46.0)
        let withoutT3 = try ServerMessage.telemetry(TelemetryPayload(system: sys, t3: nil)).data()
        let obj1 = try XCTUnwrap(JSONSerialization.jsonObject(with: withoutT3) as? [String: Any])
        XCTAssertEqual(obj1["v"] as? Int, 1)
        XCTAssertEqual(obj1["type"] as? String, "telemetry")
        XCTAssertNil(obj1["t3"])
        XCTAssertEqual((obj1["system"] as? [String: Any])?["memTotalGB"] as? Double, 16.0)

        let t3 = T3Metrics(available: true, runningThreads: 1, waitingThreads: 2, failedThreads: 0, waitingTitle: "APPROVE", quotas: [T3QuotaWindow(label: "WK", remainingPercent: 4)], todayCostUsd: 12.5, topModels: [T3ModelUsage(name: "NEON", totalTokens: 5_000_000, costUsd: 12.5)])
        let withT3 = try ServerMessage.telemetry(TelemetryPayload(system: sys, t3: t3)).data()
        let obj2 = try XCTUnwrap(JSONSerialization.jsonObject(with: withT3) as? [String: Any])
        XCTAssertNotNil(obj2["t3"])
    }

    func testSystemMetricsCollectorSanity() {
        // Verify Mach CPU_STATE tuple order: (user=0, system=1, idle=2, nice=3).
        XCTAssertEqual(SystemMetricsCollector.cpuPercent(from: (100, 50, 1000, 0), to: (120, 60, 1070, 0)), 30)
        XCTAssertEqual(SystemMetricsCollector.cpuPercent(from: (10, 10, 100, 0), to: (10, 10, 200, 0)), 0)
        let collector = SystemMetricsCollector()
        let first = collector.sample()
        XCTAssertGreaterThan(first.memTotalGB, 0)
        XCTAssertTrue((0...100).contains(first.cpuPercent))
        XCTAssertTrue((0...100).contains(first.memPercent))
        XCTAssertTrue((0...100).contains(first.diskPercent))
        XCTAssertGreaterThanOrEqual(first.swapUsedGB, 0)
    }

    func testTelemetryPollerConnectedOnlyPartialAvailabilityAndResend() {
        final class Box: @unchecked Sendable {
            let lock = NSLock()
            var payloads = [TelemetryPayload]()
            var calls = 0
        }
        let box = Box()
        let sys = SystemMetrics(cpuPercent: 25, memPercent: 70, memUsedGB: 11.2, memTotalGB: 16.0, swapUsedGB: 0.5, diskPercent: 80, diskFreeGB: 90.0)
        let limitsJSON = Data(#"{"accounts":[{"limits":{"windows":[{"kind":"weekly","label":"Weekly","remainingPercent":8}]}}]}"#.utf8)
        let poller = TelemetryPoller(
            sampleSystem: { sys },
            projectsProvider: { [] },
            t3PathProvider: { "/fake/t3" },
            commandRunner: { _, args in
                box.lock.withLock { box.calls += 1 }
                // limits succeeds, tokens fails -> partial availability must expose quotas without fake tokens
                if args == ["usage", "limits"] { return limitsJSON }
                return nil
            },
            onTelemetry: { payload in
                box.lock.withLock { box.payloads.append(payload) }
            }
        )
        // Not connected: zero polling and zero callbacks.
        usleep(50_000)
        XCTAssertEqual(box.lock.withLock { box.calls }, 0)
        XCTAssertTrue(box.lock.withLock { box.payloads.isEmpty })

        // Connect: emits system immediately, then partial T3 with quotas only.
        poller.setConnected(true)
        usleep(120_000)
        let payloads = box.lock.withLock { box.payloads }
        XCTAssertGreaterThanOrEqual(payloads.count, 2)
        XCTAssertNil(payloads.first?.t3)
        XCTAssertEqual(payloads.last?.t3?.quotas, [T3QuotaWindow(label: "WK", remainingPercent: 8)])
        XCTAssertEqual(payloads.last?.t3?.topModels, [])
        XCTAssertEqual(payloads.last?.t3?.todayCostUsd, 0)

        // Resend delivers latest cached snapshot to a taking-over client.
        let beforeResend = payloads.count
        poller.resendCurrent()
        usleep(60_000)
        XCTAssertEqual(box.lock.withLock { box.payloads.count }, beforeResend + 1)

        // Disconnect stops further emissions.
        poller.setConnected(false)
        poller.stop()
    }
}

final class ConfigTests: XCTestCase {
    func testCLIFlagParsing() throws {
        let config = try MagicPadConfig(arguments: ["--port", "9000", "--host", "127.0.0.1", "--rotate-token", "--no-telemetry"])
        XCTAssertEqual(config.port, 9000)
        XCTAssertEqual(config.host, "127.0.0.1")
        XCTAssertTrue(config.rotateToken)
        XCTAssertTrue(config.noTelemetry)
    }

    func testConstantTimeEquals() {
        XCTAssertTrue(TokenStore.constantTimeEquals("abcdef", "abcdef"))
        XCTAssertFalse(TokenStore.constantTimeEquals("abcdef", "abcdeg"))
        XCTAssertFalse(TokenStore.constantTimeEquals("abcdef", "abc"))
    }
}
