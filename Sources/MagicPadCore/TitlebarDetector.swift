import AppKit
import CryptoKit
import Foundation
import CoreGraphics
import ApplicationServices

public struct WindowDragTarget: @unchecked Sendable {
    public let axWindow: AXUIElement?
    public let origin: CGPoint
    public let pid: pid_t?

    public init(axWindow: AXUIElement? = nil, origin: CGPoint = .zero, pid: pid_t? = nil) {
        self.axWindow = axWindow
        self.origin = origin
        self.pid = pid
    }
}

public protocol TitlebarDetecting: Sendable {
    func isOverDraggableTitlebar(at point: CGPoint) -> Bool
    func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget?
}

public extension TitlebarDetecting {
    func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget? {
        isOverDraggableTitlebar(at: point) ? WindowDragTarget() : nil
    }
}

public protocol CursorDetecting: Sendable {
    func isDraggableSystemCursor() -> Bool
}

public final class SystemCursorDetector: CursorDetecting, @unchecked Sendable {
    private struct Bucket: Hashable {
        let width: Int
        let height: Int
        let hotX: Int
        let hotY: Int
    }

    private let lock = NSLock()
    private var cachedSignatures: [Bucket: Set<Data>]?

    public init() {}

    public func isDraggableSystemCursor() -> Bool {
        // `NSCursor.currentSystem` is the only public API for reading the global cursor;
        // if a future macOS release returns nil, callers gracefully fall back to CGWindow border/titlebar geometry.
        guard let cursor = NSCursor.currentSystem else { return false }
        return matches(cursor)
    }

    public func matches(_ cursor: NSCursor) -> Bool {
        let signatures = loadSignatures()
        let bucket = Self.bucket(for: cursor)
        guard let expectedHashes = signatures[bucket], !expectedHashes.isEmpty else { return false }
        guard let digest = Self.digest(for: cursor) else { return false }
        return expectedHashes.contains(digest)
    }

    private func loadSignatures() -> [Bucket: Set<Data>] {
        lock.lock()
        defer { lock.unlock() }
        if let cachedSignatures { return cachedSignatures }

        var cursors: [NSCursor] = [
            .openHand, .closedHand,
            .resizeLeftRight, .resizeUpDown,
            .resizeLeft, .resizeRight, .resizeUp, .resizeDown
        ]
        if #available(macOS 15.0, *) {
            cursors.append(.columnResize)
            cursors.append(.columnResize(directions: .left))
            cursors.append(.columnResize(directions: .right))
            cursors.append(.rowResize)
            cursors.append(.rowResize(directions: .up))
            cursors.append(.rowResize(directions: .down))
            let positions: [NSCursor.FrameResizePosition] = [
                .top, .bottom, .left, .right,
                .topLeft, .topRight, .bottomLeft, .bottomRight
            ]
            for pos in positions {
                cursors.append(.frameResize(position: pos, directions: .all))
                cursors.append(.frameResize(position: pos, directions: .inward))
                cursors.append(.frameResize(position: pos, directions: .outward))
            }
        }

        var map = [Bucket: Set<Data>]()
        for cursor in cursors {
            guard let digest = Self.digest(for: cursor) else { continue }
            map[Self.bucket(for: cursor), default: []].insert(digest)
        }
        cachedSignatures = map
        return map
    }

    private static func bucket(for cursor: NSCursor) -> Bucket {
        Bucket(
            width: Int(cursor.image.size.width.rounded()),
            height: Int(cursor.image.size.height.rounded()),
            hotX: Int(cursor.hotSpot.x.rounded()),
            hotY: Int(cursor.hotSpot.y.rounded())
        )
    }

    private static func digest(for cursor: NSCursor) -> Data? {
        guard let tiff = cursor.image.tiffRepresentation else { return nil }
        return Data(SHA256.hash(data: tiff))
    }
}

public enum TitlebarDetector {
    private static let trafficLightSubroles: Set<String> = [
        "AXCloseButton", "AXMinimizeButton", "AXFullScreenButton", "AXZoomButton"
    ]
    // AXButton is deliberately not rejected: Chromium/Electron custom titlebars
    // commonly expose their draggable chrome as button wrappers.
    private static let rejectedRoles: Set<String> = [
        "AXTextField", "AXSearchField", "AXComboBox", "AXTextArea", "AXMenu",
        "AXMenuItem", "AXMenuBar", "AXMenuBarItem", "AXScrollBar", "AXSlider"
    ]

    public static func isFullScreenFrame(_ windowFrame: CGRect, displayBounds: [CGRect]) -> Bool {
        displayBounds.contains(where: { display in
            windowFrame.minX <= display.minX + 1 &&
            windowFrame.minY <= display.minY + 1 &&
            windowFrame.width >= display.width - 2 &&
            windowFrame.height >= display.height - 2
        })
    }

    public static func isOnResizeBorder(
        point: CGPoint,
        windowFrame: CGRect?,
        windowSubrole: String?,
        hitRole: String?,
        ancestorRoles: [String],
        isFullScreen: Bool,
        displayBounds: [CGRect] = [],
        margin: CGFloat = 6
    ) -> Bool {
        guard !isFullScreen, let windowFrame, windowSubrole != "AXDesktop" else { return false }
        guard windowFrame.width > margin * 4, windowFrame.height > margin * 4 else { return false }
        guard !isFullScreenFrame(windowFrame, displayBounds: displayBounds) else { return false }
        guard !rejectedRoles.contains(hitRole ?? ""),
              !ancestorRoles.contains(where: { rejectedRoles.contains($0) }) else {
            return false
        }
        let outer = windowFrame.insetBy(dx: -margin, dy: -margin)
        let inner = windowFrame.insetBy(dx: margin, dy: margin)
        return outer.contains(point) && !inner.contains(point)
    }

    public static func shouldDragWindow(
        point: CGPoint,
        hitRole: String?,
        hitSubrole: String?,
        ancestorRoles: [String],
        windowFrame: CGRect?,
        windowSubrole: String?,
        isFullScreen: Bool,
        displayBounds: [CGRect] = []
    ) -> Bool {
        guard !isFullScreen, let windowFrame, windowSubrole != "AXDesktop" else { return false }
        guard !isFullScreenFrame(windowFrame, displayBounds: displayBounds) else { return false }
        guard !trafficLightSubroles.contains(hitSubrole ?? ""),
              !rejectedRoles.contains(hitRole ?? ""),
              !ancestorRoles.contains(where: { rejectedRoles.contains($0) }) else {
            return false
        }
        if hitRole == "AXTitleBar" || hitRole == "AXToolbar" ||
            ancestorRoles.contains(where: { $0 == "AXTitleBar" || $0 == "AXToolbar" }) {
            return true
        }
        // When AX hit-testing is unavailable, keep the standard top-left traffic-light region excluded.
        if hitRole == nil && hitSubrole == nil &&
            point.x >= windowFrame.minX && point.x <= windowFrame.minX + 78 &&
            point.y >= windowFrame.minY && point.y <= windowFrame.minY + 38 {
            return false
        }
        return windowFrame.minX <= point.x && point.x <= windowFrame.maxX &&
            windowFrame.minY <= point.y && point.y <= windowFrame.minY + 56
    }
}

public final class AXTitlebarDetector: TitlebarDetecting, @unchecked Sendable {
    private let systemWide: AXUIElement
    private let cursorDetector: CursorDetecting
    private let messagingTimeout: Float = 0.05

    public init(cursorDetector: CursorDetecting = SystemCursorDetector()) {
        self.cursorDetector = cursorDetector
        systemWide = AXUIElementCreateSystemWide()
        AXUIElementSetMessagingTimeout(systemWide, messagingTimeout)
    }

    public func isOverDraggableTitlebar(at point: CGPoint) -> Bool {
        draggableWindowTarget(at: point) != nil
    }

    public func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget? {
        // 1. System resize/splitter/grab cursor (openHand, closedHand, resize*, frameResize):
        // always route to native left-mouse drag so edges, splitters, and draggable items work directly.
        if cursorDetector.isDraggableSystemCursor() {
            return WindowDragTarget(axWindow: nil, origin: .zero, pid: nil)
        }

        // 2. CGWindowList is fast and still identifies Electron/Chromium windows
        // even when their accessibility tree does not expose AXWindow consistently.
        let cgWindow = frontmostWindow(near: point, margin: 6)
        let cgWindowFrame = cgWindow?.frame

        var hitRole: String?
        var hitSubrole: String?
        var ancestorRoles = [String]()
        var axWindow: AXUIElement?
        var axWindowFrame: CGRect?
        var windowSubrole: String?
        var isFullScreen = false

        let deadline = CFAbsoluteTimeGetCurrent() + Double(messagingTimeout)
        AXUIElementSetMessagingTimeout(systemWide, messagingTimeout)
        var hitElement: AXUIElement?
        if AXUIElementCopyElementAtPosition(systemWide, Float(point.x), Float(point.y), &hitElement) == .success,
           let hitElement,
           CFAbsoluteTimeGetCurrent() < deadline {
            AXUIElementSetMessagingTimeout(hitElement, messagingTimeout)
            hitRole = attribute(hitElement, kAXRoleAttribute as CFString) as? String
            hitSubrole = attribute(hitElement, kAXSubroleAttribute as CFString) as? String

            var current: AXUIElement? = hitElement
            for _ in 0..<16 {
                guard let node = current, CFAbsoluteTimeGetCurrent() < deadline else { break }
                AXUIElementSetMessagingTimeout(node, messagingTimeout)
                if let role = attribute(node, kAXRoleAttribute as CFString) as? String {
                    ancestorRoles.append(role)
                    if role == kAXWindowRole as String {
                        axWindow = node
                        break
                    }
                }
                if axWindow == nil, CFAbsoluteTimeGetCurrent() < deadline {
                    axWindow = axElement(attribute(node, kAXWindowAttribute as CFString))
                }
                if CFAbsoluteTimeGetCurrent() >= deadline { break }
                current = axElement(attribute(node, kAXParentAttribute as CFString))
            }
            if axWindow == nil, CFAbsoluteTimeGetCurrent() < deadline {
                axWindow = axElement(attribute(hitElement, kAXWindowAttribute as CFString))
            }
        }

        if let axWindow, CFAbsoluteTimeGetCurrent() < deadline {
            AXUIElementSetMessagingTimeout(axWindow, messagingTimeout)
            let position = cgPoint(attribute(axWindow, kAXPositionAttribute as CFString))
            let size = cgSize(attribute(axWindow, kAXSizeAttribute as CFString))
            axWindowFrame = position.flatMap { origin in size.map { CGRect(origin: origin, size: $0) } }
            windowSubrole = attribute(axWindow, kAXSubroleAttribute as CFString) as? String
            isFullScreen = (attribute(axWindow, "AXFullScreen" as CFString) as? NSNumber)?.boolValue ?? false
        }

        let resolvedFrame = axWindowFrame ?? cgWindowFrame
        let resolvedSubrole = windowSubrole ?? (hitRole == "AXDesktop" ? "AXDesktop" : nil)
        let displays = activeDisplayBounds()

        // 3. Geometric window border/corner fallback (±6pt) for Electron/Qt apps using custom resize cursors.
        if TitlebarDetector.isOnResizeBorder(
            point: point,
            windowFrame: resolvedFrame,
            windowSubrole: resolvedSubrole,
            hitRole: hitRole,
            ancestorRoles: ancestorRoles,
            isFullScreen: isFullScreen,
            displayBounds: displays
        ) {
            return WindowDragTarget(axWindow: nil, origin: .zero, pid: cgWindow?.pid)
        }

        // 4. Window titlebar / toolbar move.
        guard TitlebarDetector.shouldDragWindow(
            point: point,
            hitRole: hitRole,
            hitSubrole: hitSubrole,
            ancestorRoles: ancestorRoles,
            windowFrame: resolvedFrame,
            windowSubrole: resolvedSubrole,
            isFullScreen: isFullScreen,
            displayBounds: displays
        ) else {
            return nil
        }

        // Resolve the AppKit NSWindow AX handle for smooth direct window moves.
        let targetWindow = axWindow ?? cgWindow.flatMap { findAXWindow(pid: $0.pid, matching: $0.frame) }
        if let targetWindow {
            AXUIElementSetMessagingTimeout(targetWindow, 0.03)
            var settable = DarwinBoolean(false)
            if AXUIElementIsAttributeSettable(targetWindow, kAXPositionAttribute as CFString, &settable) == .success,
               settable.boolValue,
               let origin = cgPoint(attribute(targetWindow, kAXPositionAttribute as CFString)) ?? resolvedFrame?.origin {
                return WindowDragTarget(axWindow: targetWindow, origin: origin, pid: cgWindow?.pid)
            }
        }
        return WindowDragTarget(axWindow: nil, origin: resolvedFrame?.origin ?? .zero, pid: cgWindow?.pid)
    }

    private func findAXWindow(pid: pid_t, matching targetFrame: CGRect) -> AXUIElement? {
        let app = AXUIElementCreateApplication(pid)
        AXUIElementSetMessagingTimeout(app, messagingTimeout)
        guard let raw = attribute(app, kAXWindowsAttribute as CFString),
              let windows = raw as? [AXUIElement], !windows.isEmpty else {
            return nil
        }
        var best: (window: AXUIElement, score: CGFloat)?
        for window in windows {
            AXUIElementSetMessagingTimeout(window, 0.03)
            guard let pos = cgPoint(attribute(window, kAXPositionAttribute as CFString)),
                  let size = cgSize(attribute(window, kAXSizeAttribute as CFString)) else { continue }
            let score = abs(pos.x - targetFrame.minX) + abs(pos.y - targetFrame.minY)
                + abs(size.width - targetFrame.width) + abs(size.height - targetFrame.height)
            if best == nil || score < best!.score {
                best = (window, score)
            }
        }
        if let best, best.score <= 24 {
            return best.window
        }
        return windows.count == 1 ? windows[0] : nil
    }

    private func frontmostWindow(near point: CGPoint, margin: CGFloat) -> (pid: pid_t, frame: CGRect)? {
        guard let windows = CGWindowListCopyWindowInfo(
            [.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID
        ) as? [[String: Any]] else { return nil }
        var borderFallback: (pid: pid_t, frame: CGRect)?
        for info in windows {
            guard let layer = info[kCGWindowLayer as String] as? NSNumber, layer.intValue == 0,
                  let alpha = info[kCGWindowAlpha as String] as? NSNumber, alpha.doubleValue > 0,
                  let pidNum = info[kCGWindowOwnerPID as String] as? NSNumber,
                  let bounds = info[kCGWindowBounds as String] as? [String: Any],
                  let rect = CGRect(dictionaryRepresentation: bounds as CFDictionary) else { continue }
            if rect.contains(point) {
                return (pid_t(pidNum.int32Value), rect)
            }
            if borderFallback == nil && rect.insetBy(dx: -margin, dy: -margin).contains(point) {
                borderFallback = (pid_t(pidNum.int32Value), rect)
            }
        }
        return borderFallback
    }

    private func activeDisplayBounds() -> [CGRect] {
        var count: UInt32 = 0
        CGGetActiveDisplayList(0, nil, &count)
        guard count > 0 else { return [] }
        var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
        CGGetActiveDisplayList(count, &ids, &count)
        return ids.prefix(Int(count)).map(CGDisplayBounds)
    }

    private func axElement(_ value: CFTypeRef?) -> AXUIElement? {
        guard let value, CFGetTypeID(value) == AXUIElementGetTypeID() else { return nil }
        return unsafeDowncast(value, to: AXUIElement.self)
    }

    private func attribute(_ element: AXUIElement, _ name: CFString) -> CFTypeRef? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(element, name, &value) == .success else { return nil }
        return value
    }

    private func cgPoint(_ value: CFTypeRef?) -> CGPoint? {
        guard let value, CFGetTypeID(value) == AXValueGetTypeID(),
              AXValueGetType(value as! AXValue) == .cgPoint else { return nil }
        var result = CGPoint.zero
        return AXValueGetValue(value as! AXValue, .cgPoint, &result) ? result : nil
    }

    private func cgSize(_ value: CFTypeRef?) -> CGSize? {
        guard let value, CFGetTypeID(value) == AXValueGetTypeID(),
              AXValueGetType(value as! AXValue) == .cgSize else { return nil }
        var result = CGSize.zero
        return AXValueGetValue(value as! AXValue, .cgSize, &result) ? result : nil
    }
}
