import Foundation
import CoreGraphics
import AppKit
import ApplicationServices

public protocol InputInjecting: AnyObject, Sendable {
    func isAccessibilityGranted(prompt: Bool) -> Bool
    func move(dx: Double, dy: Double, dt: Double)
    func click(button: MouseButton, count: Int)
    func dragStart(button: MouseButton?, clickState: Int?)
    func dragMove(dx: Double, dy: Double, dt: Double)
    func dragEnd()
    func scrollStart()
    func scrollStart(hold: Bool)
    func scrollMove(dx: Double, dy: Double)
    func scrollEnd(vx: Double, vy: Double)
    func pinch(direction: PinchDirection)
    func gesture(_ name: GestureName)
    func text(_ value: String)
    func key(name: String, modifiers: [KeyModifier])
    func updateSettings(sensitivity: Double?, naturalScroll: Bool?, scrollSpeed: Double?)
    func releaseAll()
}

public extension InputInjecting {
    func scrollStart(hold: Bool) { scrollStart() }
}

public struct ScrollGestureRouter: Sendable {
    private enum AxisLock: Sendable {
        case none
        case vertical
        case horizontal
        case free
    }

    private struct ScrollSample: Sendable {
        let x: Double
        let y: Double
        let at: Date
    }

    public enum State: Equatable, Sendable {
        case inactive
        case scrolling
        case windowDragging(lastMoveAt: Date)
        case textSelecting(lastMoveAt: Date)
    }

    public enum Route: Equatable, Sendable {
        case none
        case startScroll
        case startWindowDrag
        case startTextSelect
        case scrollMove(dx: Double, dy: Double)
        case windowDragMove(dx: Double, dy: Double, dt: Double)
        case textSelectMove(dx: Double, dy: Double, dt: Double)
        case endScroll(vx: Double, vy: Double)
        case endWindowDrag
        case endTextSelect
    }

    public private(set) var state: State = .inactive
    private var axisLock: AxisLock = .none
    private var scrollSamples = [ScrollSample]()
    private var scrollPosition = (x: 0.0, y: 0.0)
    private var unlockFrames = 0
    private var lastScrollEndAt: Date?

    public init() {}

    public func isInScrollContinuation(now: Date) -> Bool {
        guard let lastScrollEndAt else { return false }
        let elapsed = now.timeIntervalSince(lastScrollEndAt)
        return elapsed >= 0 && elapsed <= 0.7
    }

    public mutating func notePointerActivity() {
        lastScrollEndAt = nil
    }

    public mutating func scrollStart(now: Date, activeDrag: Bool, isOverTitlebar: Bool, isTextSelect: Bool = false) -> Route {
        guard case .inactive = state else { return .none }
        resetAxisLock()
        if !activeDrag && isTextSelect {
            state = .textSelecting(lastMoveAt: now)
            lastScrollEndAt = nil
            return .startTextSelect
        }
        if !activeDrag && isOverTitlebar && !isInScrollContinuation(now: now) {
            state = .windowDragging(lastMoveAt: now)
            lastScrollEndAt = nil
            return .startWindowDrag
        }
        scrollSamples.append(ScrollSample(x: 0, y: 0, at: now))
        state = .scrolling
        return .startScroll
    }

    public mutating func scrollMove(now: Date, dx: Double, dy: Double) -> Route {
        switch state {
        case let .windowDragging(lastMoveAt):
            let dt = min(0.1, max(0.004, now.timeIntervalSince(lastMoveAt)))
            state = .windowDragging(lastMoveAt: now)
            return .windowDragMove(dx: dx, dy: dy, dt: dt)
        case let .textSelecting(lastMoveAt):
            let dt = min(0.1, max(0.004, now.timeIntervalSince(lastMoveAt)))
            state = .textSelecting(lastMoveAt: now)
            return .textSelectMove(dx: dx, dy: dy, dt: dt)
        case .scrolling:
            let (lockedDX, lockedDY) = applyAxisLock(now: now, dx: dx, dy: dy)
            return .scrollMove(dx: lockedDX, dy: lockedDY)
        case .inactive:
            resetAxisLock()
            return .none
        }
    }

    public mutating func scrollEnd(now: Date = Date(), vx: Double, vy: Double) -> Route {
        switch state {
        case .windowDragging:
            state = .inactive
            resetAxisLock()
            return .endWindowDrag
        case .scrolling:
            state = .inactive
            lastScrollEndAt = now
            let route: Route
            switch axisLock {
            case .vertical:
                route = .endScroll(vx: 0, vy: vy)
            case .horizontal:
                route = .endScroll(vx: vx, vy: 0)
            case .none, .free:
                route = .endScroll(vx: vx, vy: vy)
            }
            resetAxisLock()
            return route
        case .textSelecting:
            state = .inactive
            resetAxisLock()
            return .endTextSelect
        case .inactive:
            resetAxisLock()
            return .none
        }
    }

    public mutating func reset(preserveScrollContinuation: Bool = false) {
        state = .inactive
        if !preserveScrollContinuation {
            lastScrollEndAt = nil
        }
        resetAxisLock()
    }

    private mutating func resetAxisLock() {
        axisLock = .none
        scrollSamples.removeAll(keepingCapacity: true)
        scrollPosition = (0, 0)
        unlockFrames = 0
    }

    private mutating func applyAxisLock(now: Date, dx: Double, dy: Double) -> (Double, Double) {
        if let last = scrollSamples.last, now < last.at {
            scrollSamples = [ScrollSample(x: scrollPosition.x, y: scrollPosition.y, at: now)]
            unlockFrames = 0
        }
        scrollPosition.x += dx
        scrollPosition.y += dy
        scrollSamples.append(ScrollSample(x: scrollPosition.x, y: scrollPosition.y, at: now))

        let cutoff = now.addingTimeInterval(-0.1)
        while scrollSamples.count > 1 && scrollSamples[0].at < cutoff {
            scrollSamples.removeFirst()
        }
        let oldest = scrollSamples[0]
        let windowDX = scrollPosition.x - oldest.x
        let windowDY = scrollPosition.y - oldest.y
        let windowDistance = hypot(windowDX, windowDY)
        let lockAngle = 20 * Double.pi / 180
        let unlockAngle = 30 * Double.pi / 180

        if axisLock == .none && windowDistance >= 13.5 {
            let verticalAngle = atan2(abs(windowDX), abs(windowDY))
            let horizontalAngle = atan2(abs(windowDY), abs(windowDX))
            switch true {
            case verticalAngle <= lockAngle:
                axisLock = .vertical
                unlockFrames = 0
            case horizontalAngle <= lockAngle:
                axisLock = .horizontal
                unlockFrames = 0
            default:
                axisLock = .free
            }
        }

        switch axisLock {
        case .vertical:
            if windowDistance >= 9 && atan2(abs(windowDX), abs(windowDY)) >= unlockAngle {
                unlockFrames += 1
            } else {
                unlockFrames = 0
            }
            if unlockFrames >= 2 {
                axisLock = .free
                unlockFrames = 0
                return (dx, dy)
            }
            return (0, dy)
        case .horizontal:
            if windowDistance >= 9 && atan2(abs(windowDY), abs(windowDX)) >= unlockAngle {
                unlockFrames += 1
            } else {
                unlockFrames = 0
            }
            if unlockFrames >= 2 {
                axisLock = .free
                unlockFrames = 0
                return (dx, dy)
            }
            return (dx, 0)
        case .none, .free:
            return (dx, dy)
        }
    }
}

public final class CGInputEngine: InputInjecting, @unchecked Sendable {
    private let queue = DispatchQueue(label: "magicpad.input")
    private var physics = PointerPhysics()
    private var sensitivity = 1.3
    private var naturalScroll = true
    private var scrollSpeed = 1.0
    private var activeDrag: CGMouseButton?
    private var activeDragClickState = 1
    private var activeDragExplicitClickState = false
    private var scrollActive = false
    private var hasSentScrollBegan = false
    private var scrollRemX = 0.0
    private var scrollRemY = 0.0
    private var momentum: DispatchSourceTimer?
    private var hasSentMomentumBegan = false
    private var lastClickTime = Date.distantPast
    private var lastClickPos = CGPoint.zero
    private var clickCount = 0
    private var displayCache = [CGRect]()
    private var displayCacheAt = Date.distantPast
    private struct AXWindowDrag {
        let window: AXUIElement
        var origin: CGPoint
    }

    private let titlebarDetector: TitlebarDetecting
    private let now: () -> Date
    private let cursorLocation: () -> CGPoint?
    private let eventPoster: (CGEvent) -> Void
    private var scrollRoute = ScrollGestureRouter()
    private var activeAXWindowDrag: AXWindowDrag?

    public init(
        titlebarDetector: TitlebarDetecting = AXTitlebarDetector(),
        now: @escaping () -> Date = Date.init,
        cursorLocation: @escaping () -> CGPoint? = { CGEvent(source: nil)?.location },
        eventPoster: @escaping (CGEvent) -> Void = { $0.post(tap: .cghidEventTap) }
    ) {
        self.titlebarDetector = titlebarDetector
        self.now = now
        self.cursorLocation = cursorLocation
        self.eventPoster = eventPoster
    }

    public func isAccessibilityGranted(prompt: Bool) -> Bool {
        if prompt {
            let options = ["AXTrustedCheckOptionPrompt": true] as CFDictionary
            return AXIsProcessTrustedWithOptions(options)
        }
        return AXIsProcessTrustedWithOptions(nil)
    }

    public func move(dx: Double, dy: Double, dt: Double) {
        queue.async {
            self.cancelMomentum()
            self.scrollRoute.notePointerActivity()
            self.physics.resetIfStale(now: self.now())
            let p = self.physics.apply(dx: dx, dy: dy, dt: dt, sensitivity: self.sensitivity)
            self.postMove(p, eventType: .mouseMoved)
        }
    }

    public func click(button: MouseButton, count: Int) {
        queue.async {
            self.cancelMomentum()
            self.scrollRoute.notePointerActivity()
            self.physics.reset()
            let cgButton = self.cgButton(button)
            guard let pos = CGEvent(source: nil)?.location else { return }
            let now = self.now()
            let clickState: Int
            if count > 1 {
                clickState = 1
            } else if button == .left,
                      now.timeIntervalSince(self.lastClickTime) <= NSEvent.doubleClickInterval,
                      hypot(self.lastClickPos.x - pos.x, self.lastClickPos.y - pos.y) <= 6 {
                clickState = min(3, self.clickCount + 1)
            } else {
                clickState = 1
            }

            for state in (count > 1 ? 1...count : clickState...clickState) {
                let down = CGEvent(mouseEventSource: nil, mouseType: self.mouseType(button: cgButton, down: true), mouseCursorPosition: pos, mouseButton: cgButton)
                let up = CGEvent(mouseEventSource: nil, mouseType: self.mouseType(button: cgButton, down: false), mouseCursorPosition: pos, mouseButton: cgButton)
                down?.setIntegerValueField(.mouseEventClickState, value: Int64(state))
                up?.setIntegerValueField(.mouseEventClickState, value: Int64(state))
                down?.post(tap: .cghidEventTap)
                up?.post(tap: .cghidEventTap)
            }

            if count == 1 {
                self.clickCount = clickState
                self.lastClickTime = now
                self.lastClickPos = pos
            } else {
                self.clickCount = 0
                self.lastClickTime = .distantPast
            }
        }
    }

    public func dragStart(button: MouseButton?, clickState explicitClickState: Int? = nil) {
        queue.async {
            self.cancelMomentum()
            self.scrollRoute.notePointerActivity()
            self.startDrag(button: button, clickState: explicitClickState)
        }
    }

    public func dragMove(dx: Double, dy: Double, dt: Double) {
        queue.async {
            guard let button = self.activeDrag else { return }
            self.physics.resetIfStale(now: self.now())
            let p = self.physics.apply(dx: dx, dy: dy, dt: dt, sensitivity: self.sensitivity)
            let eventType: CGEventType
            switch button {
            case .right: eventType = .rightMouseDragged
            case .center: eventType = .otherMouseDragged
            default: eventType = .leftMouseDragged
            }
            self.postMove(p, eventType: eventType)
        }
    }

    public func dragEnd() { queue.async { self.endDrag() } }

    public func scrollStart() { scrollStart(hold: false) }

    public func scrollStart(hold: Bool) {
        queue.async {
            self.cancelMomentum()
            let timestamp = self.now()
            guard let point = self.cursorLocation() else { return }
            let inContinuation = self.scrollRoute.isInScrollContinuation(now: timestamp)
            let target: ScrollTarget
            if self.activeDrag == nil && self.activeAXWindowDrag == nil {
                target = self.titlebarDetector.resolveScrollTarget(at: point, hold: hold, allowWindowDrag: !inContinuation)
            } else {
                target = .scroll
            }
            let isOverTitlebar: Bool
            let isTextSelect: Bool
            switch target {
            case .windowDrag: isOverTitlebar = true; isTextSelect = false
            case .textSelect: isOverTitlebar = false; isTextSelect = true
            case .scroll: isOverTitlebar = false; isTextSelect = false
            }
            let route = self.scrollRoute.scrollStart(
                now: timestamp,
                activeDrag: self.activeDrag != nil || self.activeAXWindowDrag != nil,
                isOverTitlebar: isOverTitlebar,
                isTextSelect: isTextSelect
            )
            switch route {
            case .startTextSelect:
                self.scrollActive = false
                self.activeAXWindowDrag = nil
                self.physics.reset()
                self.startDrag(button: .left, clickState: 1)
            case .startWindowDrag:
                self.scrollActive = false
                self.physics.reset()
                if case let .windowDrag(windowTarget) = target, let axWindow = windowTarget.axWindow {
                    AXUIElementSetMessagingTimeout(axWindow, 0.03)
                    AXUIElementPerformAction(axWindow, kAXRaiseAction as CFString)
                    if let pid = windowTarget.pid {
                        NSRunningApplication(processIdentifier: pid)?.activate()
                    }
                    self.activeAXWindowDrag = AXWindowDrag(window: axWindow, origin: windowTarget.origin)
                } else {
                    self.startDrag(button: .left, clickState: 1)
                }
            case .startScroll:
                self.physics.reset()
                self.scrollActive = true
                self.hasSentScrollBegan = false
                self.scrollRemX = 0
                self.scrollRemY = 0
                self.postScroll(dx: 0, dy: 0, phase: 128, momentum: 0)
            default:
                break
            }
        }
    }

    public func scrollMove(dx: Double, dy: Double) {
        queue.async {
            let timestamp = self.now()
            switch self.scrollRoute.scrollMove(now: timestamp, dx: dx, dy: dy) {
            case let .textSelectMove(x, y, dt):
                guard self.activeDrag != nil else { return }
                self.physics.resetIfStale(now: timestamp)
                let p = self.physics.apply(dx: x * Self.textSelectSpeedCompensation, dy: y * Self.textSelectSpeedCompensation, dt: dt, sensitivity: self.sensitivity)
                self.postMove(p, eventType: .leftMouseDragged)
            case let .windowDragMove(x, y, dt):
                if var axDrag = self.activeAXWindowDrag {
                    self.physics.resetIfStale(now: timestamp)
                    let p = self.physics.apply(dx: x * 1.54, dy: y * 1.54, dt: dt, sensitivity: self.sensitivity)
                    axDrag.origin.x += p.x
                    axDrag.origin.y += p.y
                    var nextOrigin = axDrag.origin
                    if let value = AXValueCreate(.cgPoint, &nextOrigin) {
                        AXUIElementSetAttributeValue(axDrag.window, kAXPositionAttribute as CFString, value)
                    }
                    self.activeAXWindowDrag = axDrag
                    self.postMove(p, eventType: .mouseMoved)
                    return
                }
                guard self.activeDrag != nil else { return }
                self.physics.resetIfStale(now: timestamp)
                let p = self.physics.apply(dx: x * 1.54, dy: y * 1.54, dt: dt, sensitivity: self.sensitivity)
                self.postMove(p, eventType: .leftMouseDragged)
            case let .scrollMove(x, y):
                guard self.scrollActive else { return }
                let phase: Int64 = self.hasSentScrollBegan ? 2 : 1
                self.postScroll(dx: x, dy: y, phase: phase, momentum: 0)
                self.hasSentScrollBegan = true
            default:
                break
            }
        }
    }

    public func scrollEnd(vx: Double, vy: Double) {
        queue.async {
            let timestamp = self.now()
            switch self.scrollRoute.scrollEnd(now: timestamp, vx: vx, vy: vy) {
            case .endTextSelect:
                self.endDrag()
            case .endWindowDrag:
                self.endDrag()
            case let .endScroll(x, y):
                self.physics.reset()
                guard self.scrollActive else { return }
                self.postScroll(dx: 0, dy: 0, phase: 4, momentum: 0)
                self.scrollActive = false
                self.hasSentScrollBegan = false
                if hypot(x, y) > 50 { self.startMomentum(vx: x, vy: y) }
            default:
                break
            }
        }
    }

    public func pinch(direction: PinchDirection) { key(name: direction == .in ? "minus" : "plus", modifiers: [.cmd]) }

    public func gesture(_ name: GestureName) {
        switch name {
        case .missionControl: key(name: "up", modifiers: [.ctrl])
        case .appExpose: key(name: "down", modifiers: [.ctrl])
        case .spaceLeft: key(name: "left", modifiers: [.ctrl])
        case .spaceRight: key(name: "right", modifiers: [.ctrl])
        case .showDesktop: key(name: "f11", modifiers: [])
        case .launchpad:
            let fm = FileManager.default
            let candidates = ["/System/Applications/Apps.app", "/System/Applications/Launchpad.app"]
            if let path = candidates.first(where: { fm.fileExists(atPath: $0) }) {
                NSWorkspace.shared.openApplication(at: URL(fileURLWithPath: path), configuration: NSWorkspace.OpenConfiguration())
            }
        }
    }

    public func text(_ value: String) {
        queue.async {
            for scalar in value.unicodeScalars {
                if scalar == "\n" || scalar == "\r" {
                    self.postKey(code: 36, flags: [])
                    continue
                }
                let units = Array(String(scalar).utf16)
                var mutableUnits = units
                let down = CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: true)
                down?.keyboardSetUnicodeString(stringLength: mutableUnits.count, unicodeString: &mutableUnits)
                down?.post(tap: .cghidEventTap)
                CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: false)?.post(tap: .cghidEventTap)
            }
        }
    }

    public func key(name: String, modifiers: [KeyModifier]) {
        queue.async {
            guard let code = Self.keyCodes[name.lowercased()] else { return }
            let flags = modifiers.reduce(CGEventFlags()) { result, modifier in result.union(modifier.flag) }
            self.postKey(code: code, flags: flags)
        }
    }

    public func updateSettings(sensitivity: Double?, naturalScroll: Bool?, scrollSpeed: Double?) {
        queue.async {
            if let sensitivity { self.sensitivity = sensitivity }
            if let naturalScroll { self.naturalScroll = naturalScroll }
            if let scrollSpeed { self.scrollSpeed = scrollSpeed }
        }
    }

    public func releaseAll() {
        queue.sync {
            self.endDrag()
            self.scrollRoute.reset(preserveScrollContinuation: true)
            self.scrollActive = false
            self.hasSentScrollBegan = false
            self.scrollRemX = 0
            self.scrollRemY = 0
            self.cancelMomentum()
            self.physics.reset()
            self.clearSyntheticModifiers([.maskControl, .maskCommand, .maskAlternate, .maskShift])
        }
    }

    private func startDrag(button: MouseButton?, clickState explicitClickState: Int?) {
        guard activeDrag == nil else { return }
        physics.reset()
        let cgButton = cgButton(button ?? .left)
        guard let pos = cursorLocation() else { return }
        let now = self.now()
        let clickState: Int
        if let explicitClickState {
            clickState = explicitClickState
            activeDragExplicitClickState = true
            clickCount = 0
            lastClickTime = .distantPast
        } else if cgButton == .left,
                  now.timeIntervalSince(lastClickTime) <= NSEvent.doubleClickInterval,
                  hypot(lastClickPos.x - pos.x, lastClickPos.y - pos.y) <= 6 {
            clickState = min(3, clickCount + 1)
            activeDragExplicitClickState = false
            clickCount = clickState
            lastClickTime = now
            lastClickPos = pos
        } else {
            clickState = 1
            activeDragExplicitClickState = false
            if cgButton == .left {
                clickCount = 1
                lastClickTime = now
                lastClickPos = pos
            }
        }
        activeDrag = cgButton
        activeDragClickState = clickState
        if let down = CGEvent(mouseEventSource: nil, mouseType: mouseType(button: cgButton, down: true), mouseCursorPosition: pos, mouseButton: cgButton) {
            down.setIntegerValueField(.mouseEventClickState, value: Int64(clickState))
            eventPoster(down)
        }
    }

    private func postMove(_ p: CGPoint, eventType: CGEventType) {
        guard let current = cursorLocation() else { return }
        let target = DisplayGeometry.clampToDisplays(CGPoint(x: current.x + p.x, y: current.y + p.y), displays: displays())
        if let e = CGEvent(mouseEventSource: nil, mouseType: eventType, mouseCursorPosition: target, mouseButton: activeDrag ?? .left) {
            e.setIntegerValueField(.mouseEventDeltaX, value: Int64(p.x))
            e.setIntegerValueField(.mouseEventDeltaY, value: Int64(p.y))
            eventPoster(e)
        }
    }

    private func postScroll(dx: Double, dy: Double, phase: Int64, momentum: Int64) {
        let wheel1: Int32
        let wheel2: Int32
        if dx == 0 && dy == 0 {
            wheel1 = 0
            wheel2 = 0
        } else {
            let scaleY = 2.4 * scrollSpeed
            let scaleX = 3.4 * scrollSpeed
            let signedDX = (naturalScroll ? dx : -dx) * scaleX
            let signedDY = (naturalScroll ? dy : -dy) * scaleY
            scrollRemX += signedDX
            scrollRemY += signedDY
            let outX = scrollRemX.rounded(.towardZero)
            let outY = scrollRemY.rounded(.towardZero)
            scrollRemX -= outX
            scrollRemY -= outY
            if outX == 0 && outY == 0 && phase != 1 && momentum != 1 { return }
            wheel1 = Int32(clamping: Int64(outY))
            wheel2 = Int32(clamping: Int64(outX))
        }
        let e = CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 2, wheel1: wheel1, wheel2: wheel2, wheel3: 0)
        e?.setIntegerValueField(.scrollWheelEventIsContinuous, value: 1)
        e?.setIntegerValueField(.scrollWheelEventScrollPhase, value: phase)
        e?.setIntegerValueField(.scrollWheelEventMomentumPhase, value: momentum)
        e?.post(tap: .cghidEventTap)
    }

    private func startMomentum(vx: Double, vy: Double) {
        cancelMomentum()
        var x = vx
        var y = vy
        hasSentMomentumBegan = false
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now(), repeating: .milliseconds(16))
        timer.setEventHandler { [weak self] in
            guard let self else { return }
            x *= 0.92
            y *= 0.92
            if hypot(x, y) < 50 {
                if self.hasSentMomentumBegan { self.postScroll(dx: 0, dy: 0, phase: 0, momentum: 3) }
                self.hasSentMomentumBegan = false
                self.momentum?.cancel()
                self.momentum = nil
                return
            }
            let phase: Int64 = self.hasSentMomentumBegan ? 2 : 1
            self.postScroll(dx: x / 60, dy: y / 60, phase: 0, momentum: phase)
            self.hasSentMomentumBegan = true
        }
        momentum = timer
        timer.resume()
    }

    private func cancelMomentum() {
        if hasSentMomentumBegan { postScroll(dx: 0, dy: 0, phase: 0, momentum: 3) }
        hasSentMomentumBegan = false
        momentum?.cancel()
        momentum = nil
    }

    private func endDrag() {
        let hadDrag = activeDrag != nil || activeAXWindowDrag != nil
        defer {
            activeAXWindowDrag = nil
            activeDrag = nil
            activeDragClickState = 1
            if activeDragExplicitClickState {
                clickCount = 0
                lastClickTime = .distantPast
                activeDragExplicitClickState = false
            }
            physics.reset()
            scrollRoute.reset(preserveScrollContinuation: !hadDrag)
        }
        guard let button = activeDrag else { return }
        if let pos = cursorLocation(),
           let up = CGEvent(mouseEventSource: nil, mouseType: mouseType(button: button, down: false), mouseCursorPosition: pos, mouseButton: button) {
            up.setIntegerValueField(.mouseEventClickState, value: Int64(activeDragClickState))
            eventPoster(up)
        }
    }

    private func postKey(code: CGKeyCode, flags: CGEventFlags) {
        let source = CGEventSource(stateID: .privateState)
        let down = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: true)
        let up = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: false)
        down?.flags = flags
        up?.flags = []
        down?.post(tap: .cghidEventTap)
        up?.post(tap: .cghidEventTap)
        if !flags.isEmpty {
            clearSyntheticModifiers(flags)
        }
    }

    private func clearSyntheticModifiers(_ flags: CGEventFlags) {
        let source = CGEventSource(stateID: .privateState)
        let mapping: [(CGEventFlags, CGKeyCode)] = [
            (.maskControl, 59),
            (.maskCommand, 55),
            (.maskAlternate, 58),
            (.maskShift, 56)
        ]
        for (flag, keyCode) in mapping where flags.contains(flag) {
            let release = CGEvent(keyboardEventSource: source, virtualKey: keyCode, keyDown: false)
            release?.flags = []
            release?.post(tap: .cghidEventTap)
        }
    }

    private func mouseType(button: CGMouseButton, down: Bool) -> CGEventType {
        if button == .right { return down ? .rightMouseDown : .rightMouseUp }
        if button == .center { return down ? .otherMouseDown : .otherMouseUp }
        return down ? .leftMouseDown : .leftMouseUp
    }

    private func cgButton(_ button: MouseButton) -> CGMouseButton {
        button == .right ? .right : (button == .middle ? .center : .left)
    }

    private func displays() -> [CGRect] {
        let now = Date()
        if now.timeIntervalSince(displayCacheAt) < 1 { return displayCache }
        var count: UInt32 = 0
        CGGetActiveDisplayList(0, nil, &count)
        var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
        CGGetActiveDisplayList(count, &ids, &count)
        displayCache = ids.map(CGDisplayBounds)
        displayCacheAt = now
        return displayCache
    }

    private static let textSelectSpeedCompensation = 1.54

    private static let keyCodes: [String: CGKeyCode] = [
        "enter": 36, "backspace": 51, "delete": 117, "escape": 53, "tab": 48, "space": 49,
        "up": 126, "down": 125, "left": 123, "right": 124, "home": 115, "end": 119,
        "plus": 24, "minus": 27, "volumeup": 72, "volumedown": 73, "mute": 74, "playpause": 16,
        "f11": 103, "a": 0, "b": 11, "c": 8, "d": 2, "e": 14, "f": 3, "g": 5, "h": 4,
        "i": 34, "j": 38, "k": 40, "l": 37, "m": 46, "n": 45, "o": 31, "p": 35,
        "q": 12, "r": 15, "s": 1, "t": 17, "u": 32, "v": 9, "w": 13, "x": 7,
        "y": 16, "z": 6, "0": 29, "1": 18, "2": 19, "3": 20, "4": 21, "5": 23,
        "6": 22, "7": 26, "8": 28, "9": 25
    ]
}

private extension KeyModifier {
    var flag: CGEventFlags {
        switch self {
        case .cmd: return .maskCommand
        case .ctrl: return .maskControl
        case .opt: return .maskAlternate
        case .shift: return .maskShift
        }
    }
}

private extension String.UTF16View {
    func safeChunks(of size: Int) -> [[UInt16]] {
        var result = [[UInt16]]()
        var chunk = [UInt16]()
        for unit in self {
            if chunk.count == size {
                if let last = chunk.last, last >= 0xD800 && last <= 0xDBFF {
                    chunk.append(unit)
                    result.append(chunk)
                    chunk.removeAll(keepingCapacity: true)
                    continue
                }
                result.append(chunk)
                chunk.removeAll(keepingCapacity: true)
            }
            chunk.append(unit)
        }
        if !chunk.isEmpty { result.append(chunk) }
        return result
    }
}
