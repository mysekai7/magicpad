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

public enum ScrollTarget: @unchecked Sendable {
    case scroll
    case textSelect
    case windowDrag(WindowDragTarget)
}

public protocol TitlebarDetecting: Sendable {
    func isOverDraggableTitlebar(at point: CGPoint) -> Bool
    func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget?
    func resolveScrollTarget(at point: CGPoint, hold: Bool, allowWindowDrag: Bool) -> ScrollTarget
}

public extension TitlebarDetecting {
    func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget? {
        isOverDraggableTitlebar(at: point) ? WindowDragTarget() : nil
    }

    func resolveScrollTarget(at point: CGPoint, hold: Bool, allowWindowDrag: Bool) -> ScrollTarget {
        guard allowWindowDrag, let target = draggableWindowTarget(at: point) else { return .scroll }
        return .windowDrag(target)
    }
}

public protocol CursorDetecting: Sendable {
    func isDraggableSystemCursor() -> Bool
    func isTextSelectionCursor() -> Bool
}

public extension CursorDetecting {
    func isTextSelectionCursor() -> Bool { false }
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
    private var cachedTextSignatures: [Bucket: Set<Data>]?

    public init() {}

    public func isDraggableSystemCursor() -> Bool {
        // `NSCursor.currentSystem` is the only public API for reading the global cursor;
        // if a future macOS release returns nil, callers gracefully fall back to CGWindow border/titlebar geometry.
        guard let cursor = NSCursor.currentSystem else { return false }
        return matches(cursor)
    }

    public func isTextSelectionCursor() -> Bool {
        guard let cursor = NSCursor.currentSystem else { return false }
        return matchesTextCursor(cursor)
    }

    public func matches(_ cursor: NSCursor) -> Bool {
        let signatures = loadSignatures()
        let bucket = Self.bucket(for: cursor)
        guard let expectedHashes = signatures[bucket], !expectedHashes.isEmpty else { return false }
        let cursorDigests = Self.digests(for: cursor)
        return !cursorDigests.isDisjoint(with: expectedHashes)
    }

    public func matchesTextCursor(_ cursor: NSCursor) -> Bool {
        let signatures = loadTextSignatures()
        let bucket = Self.bucket(for: cursor)
        guard let expectedHashes = signatures[bucket], !expectedHashes.isEmpty else { return false }
        let cursorDigests = Self.digests(for: cursor)
        return !cursorDigests.isDisjoint(with: expectedHashes)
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
            let cursorDigests = Self.digests(for: cursor)
            guard !cursorDigests.isEmpty else { continue }
            map[Self.bucket(for: cursor), default: []].formUnion(cursorDigests)
        }
        if !map.isEmpty { cachedSignatures = map }
        return map
    }

    private func loadTextSignatures() -> [Bucket: Set<Data>] {
        lock.lock()
        defer { lock.unlock() }
        if let cachedTextSignatures { return cachedTextSignatures }
        var map = [Bucket: Set<Data>]()
        for cursor in [NSCursor.iBeam, NSCursor.iBeamCursorForVerticalLayout] {
            let cursorDigests = Self.digests(for: cursor)
            guard !cursorDigests.isEmpty else { continue }
            map[Self.bucket(for: cursor), default: []].formUnion(cursorDigests)
        }
        if !map.isEmpty { cachedTextSignatures = map }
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

    private static func digests(for cursor: NSCursor) -> Set<Data> {
        var result = Set<Data>()
        if let tiff = cursor.image.tiffRepresentation {
            result.insert(Data(SHA256.hash(data: tiff)))
        }
        for rep in cursor.image.representations {
            guard let bitmap = rep as? NSBitmapImageRep,
                  let cgImage = bitmap.cgImage else { continue }
            let width = cgImage.width
            let height = cgImage.height
            guard width > 0, height > 0 else { continue }
            var pixels = Data(count: width * height * 4)
            let rendered = pixels.withUnsafeMutableBytes { raw -> Bool in
                guard let base = raw.baseAddress,
                      let ctx = CGContext(
                          data: base,
                          width: width,
                          height: height,
                          bitsPerComponent: 8,
                          bytesPerRow: width * 4,
                          space: CGColorSpaceCreateDeviceRGB(),
                          bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
                      ) else { return false }
                ctx.draw(cgImage, in: CGRect(x: 0, y: 0, width: width, height: height))
                return true
            }
            if rendered {
                result.insert(Data(SHA256.hash(data: pixels)))
            }
        }
        return result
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

    public static func isSelectableTextTarget(
        hitRole: String?,
        ancestorRoles: [String],
        isEnabled: Bool?,
        hasSelectableTextRange: Bool
    ) -> Bool {
        guard isEnabled != false else { return false }
        let textRoles: Set<String> = ["AXTextField", "AXSearchField", "AXTextArea"]
        if textRoles.contains(hitRole ?? "") || ancestorRoles.contains(where: textRoles.contains) {
            return true
        }
        return hitRole == "AXStaticText" && hasSelectableTextRange
    }

    public static func isFullScreenFrame(_ windowFrame: CGRect, displayBounds: [CGRect]) -> Bool {
        displayBounds.contains(where: { display in
            windowFrame.minX <= display.minX + 1 &&
            windowFrame.minY <= display.minY + 1 &&
            windowFrame.maxX >= display.maxX - 1 &&
            windowFrame.maxY >= display.maxY - 1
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
    private let messagingTimeout: Float = 0.08

    public init(cursorDetector: CursorDetecting = SystemCursorDetector()) {
        self.cursorDetector = cursorDetector
        systemWide = AXUIElementCreateSystemWide()
        AXUIElementSetMessagingTimeout(systemWide, messagingTimeout)
    }

    public func isOverDraggableTitlebar(at point: CGPoint) -> Bool {
        draggableWindowTarget(at: point) != nil
    }

    public func resolveScrollTarget(at point: CGPoint, hold: Bool, allowWindowDrag: Bool) -> ScrollTarget {
        if hold && cursorDetector.isTextSelectionCursor() {
            return .textSelect
        }
        if hold && allowWindowDrag && cursorDetector.isDraggableSystemCursor() {
            return .windowDrag(WindowDragTarget(axWindow: nil, origin: .zero, pid: nil))
        }
        if hold {
            let info = lookup(at: point, stopOnTextTarget: true, includeWindowGeometry: allowWindowDrag)
            if TitlebarDetector.isSelectableTextTarget(
                hitRole: info.hitRole,
                ancestorRoles: info.ancestorRoles,
                isEnabled: info.isEnabled,
                hasSelectableTextRange: info.hasSelectableTextRange
            ) { return .textSelect }
            guard allowWindowDrag else { return .scroll }
            guard let target = windowDragTarget(from: info, point: point) else { return .scroll }
            return .windowDrag(target)
        } else if !allowWindowDrag {
            return .scroll
        }
        guard let target = draggableWindowTarget(at: point) else { return .scroll }
        return .windowDrag(target)
    }

    public func draggableWindowTarget(at point: CGPoint) -> WindowDragTarget? {
        // System resize/splitter/grab cursors always route to native left-mouse drag.
        if cursorDetector.isDraggableSystemCursor() {
            return WindowDragTarget(axWindow: nil, origin: .zero, pid: nil)
        }
        return windowDragTarget(from: lookup(at: point, stopOnTextTarget: false, includeWindowGeometry: true), point: point)
    }

    private struct AXHitInfo {
        let cgWindow: (pid: pid_t, frame: CGRect)?
        let cgWindowFrame: CGRect?
        let hitRole: String?
        let hitSubrole: String?
        let ancestorRoles: [String]
        let axWindow: AXUIElement?
        let axWindowFrame: CGRect?
        let windowSubrole: String?
        let isFullScreen: Bool
        let isEnabled: Bool?
        let hasSelectableTextRange: Bool
        let displays: [CGRect]
    }

    private func remainingTimeout(until deadline: CFAbsoluteTime) -> Float? {
        let remaining = deadline - CFAbsoluteTimeGetCurrent()
        guard remaining > 0.002 else { return nil }
        return Float(min(remaining, Double(messagingTimeout)))
    }

    private func lookup(at point: CGPoint, stopOnTextTarget: Bool, includeWindowGeometry: Bool) -> AXHitInfo {
        let cgWindow = includeWindowGeometry ? frontmostWindow(near: point, margin: 6) : nil
        let cgWindowFrame = cgWindow?.frame
        var hitRole: String?
        var hitSubrole: String?
        var ancestorRoles = [String]()
        var axWindow: AXUIElement?
        var axWindowFrame: CGRect?
        var windowSubrole: String?
        var isFullScreen = false
        var isEnabled: Bool?
        var hasSelectableTextRange = false
        let deadline = CFAbsoluteTimeGetCurrent() + Double(messagingTimeout)
        AXUIElementSetMessagingTimeout(systemWide, messagingTimeout)
        var hitElement: AXUIElement?
        if AXUIElementCopyElementAtPosition(systemWide, Float(point.x), Float(point.y), &hitElement) == .success,
           let hitElement,
           let t0 = remainingTimeout(until: deadline) {
            AXUIElementSetMessagingTimeout(hitElement, t0)
            hitRole = attribute(hitElement, kAXRoleAttribute as CFString) as? String
            if let t = remainingTimeout(until: deadline) {
                AXUIElementSetMessagingTimeout(hitElement, t)
                hitSubrole = attribute(hitElement, kAXSubroleAttribute as CFString) as? String
            }
            if stopOnTextTarget, let t = remainingTimeout(until: deadline) {
                AXUIElementSetMessagingTimeout(hitElement, t)
                isEnabled = (attribute(hitElement, kAXEnabledAttribute as CFString) as? NSNumber)?.boolValue
            }
            if stopOnTextTarget, hitRole == "AXStaticText", let t = remainingTimeout(until: deadline) {
                AXUIElementSetMessagingTimeout(hitElement, t)
                hasSelectableTextRange = attribute(hitElement, kAXSelectedTextRangeAttribute as CFString) != nil
            }
            if stopOnTextTarget && TitlebarDetector.isSelectableTextTarget(
                hitRole: hitRole,
                ancestorRoles: ancestorRoles,
                isEnabled: isEnabled,
                hasSelectableTextRange: hasSelectableTextRange
            ) {
                return AXHitInfo(cgWindow: cgWindow, cgWindowFrame: cgWindowFrame, hitRole: hitRole, hitSubrole: hitSubrole, ancestorRoles: ancestorRoles, axWindow: nil, axWindowFrame: nil, windowSubrole: nil, isFullScreen: false, isEnabled: isEnabled, hasSelectableTextRange: hasSelectableTextRange, displays: [])
            }
            var current: AXUIElement? = hitElement
            for _ in 0..<16 {
                guard let node = current, let t = remainingTimeout(until: deadline) else { break }
                AXUIElementSetMessagingTimeout(node, t)
                if let role = attribute(node, kAXRoleAttribute as CFString) as? String {
                    ancestorRoles.append(role)
                    if stopOnTextTarget && ["AXTextField", "AXSearchField", "AXTextArea"].contains(role) {
                        if let tEn = remainingTimeout(until: deadline) {
                            AXUIElementSetMessagingTimeout(node, tEn)
                            if (attribute(node, kAXEnabledAttribute as CFString) as? NSNumber)?.boolValue == false {
                                isEnabled = false
                            }
                        }
                        if TitlebarDetector.isSelectableTextTarget(
                            hitRole: hitRole,
                            ancestorRoles: ancestorRoles,
                            isEnabled: isEnabled,
                            hasSelectableTextRange: hasSelectableTextRange
                        ) {
                            return AXHitInfo(cgWindow: cgWindow, cgWindowFrame: cgWindowFrame, hitRole: hitRole, hitSubrole: hitSubrole, ancestorRoles: ancestorRoles, axWindow: nil, axWindowFrame: nil, windowSubrole: nil, isFullScreen: false, isEnabled: isEnabled, hasSelectableTextRange: hasSelectableTextRange, displays: [])
                        }
                    }
                    if role == kAXWindowRole as String {
                        axWindow = node
                        break
                    }
                }
                if includeWindowGeometry && axWindow == nil, let tWin = remainingTimeout(until: deadline) {
                    AXUIElementSetMessagingTimeout(node, tWin)
                    axWindow = axElement(attribute(node, kAXWindowAttribute as CFString))
                }
                guard let tPar = remainingTimeout(until: deadline) else { break }
                AXUIElementSetMessagingTimeout(node, tPar)
                current = axElement(attribute(node, kAXParentAttribute as CFString))
            }
            if includeWindowGeometry && axWindow == nil, let tHitWin = remainingTimeout(until: deadline) {
                AXUIElementSetMessagingTimeout(hitElement, tHitWin)
                axWindow = axElement(attribute(hitElement, kAXWindowAttribute as CFString))
            }
        }
        if includeWindowGeometry, let axWindow, let tWin = remainingTimeout(until: deadline) {
            AXUIElementSetMessagingTimeout(axWindow, tWin)
            let position = cgPoint(attribute(axWindow, kAXPositionAttribute as CFString))
            let size = remainingTimeout(until: deadline).flatMap { t in
                AXUIElementSetMessagingTimeout(axWindow, t)
                return cgSize(attribute(axWindow, kAXSizeAttribute as CFString))
            }
            axWindowFrame = position.flatMap { origin in size.map { CGRect(origin: origin, size: $0) } }
            if let tSub = remainingTimeout(until: deadline) {
                AXUIElementSetMessagingTimeout(axWindow, tSub)
                windowSubrole = attribute(axWindow, kAXSubroleAttribute as CFString) as? String
            }
            if let tFS = remainingTimeout(until: deadline) {
                AXUIElementSetMessagingTimeout(axWindow, tFS)
                isFullScreen = (attribute(axWindow, "AXFullScreen" as CFString) as? NSNumber)?.boolValue ?? false
            }
        }
        return AXHitInfo(cgWindow: cgWindow, cgWindowFrame: cgWindowFrame, hitRole: hitRole, hitSubrole: hitSubrole, ancestorRoles: ancestorRoles, axWindow: axWindow, axWindowFrame: axWindowFrame, windowSubrole: windowSubrole, isFullScreen: isFullScreen, isEnabled: isEnabled, hasSelectableTextRange: hasSelectableTextRange, displays: includeWindowGeometry ? activeDisplayBounds() : [])
    }

    private func windowDragTarget(from info: AXHitInfo, point: CGPoint) -> WindowDragTarget? {
        let resolvedFrame = info.axWindowFrame ?? info.cgWindowFrame
        let resolvedSubrole = info.windowSubrole ?? (info.hitRole == "AXDesktop" ? "AXDesktop" : nil)
        if TitlebarDetector.isOnResizeBorder(point: point, windowFrame: resolvedFrame, windowSubrole: resolvedSubrole, hitRole: info.hitRole, ancestorRoles: info.ancestorRoles, isFullScreen: info.isFullScreen, displayBounds: info.displays) {
            return WindowDragTarget(axWindow: nil, origin: .zero, pid: info.cgWindow?.pid)
        }
        guard TitlebarDetector.shouldDragWindow(point: point, hitRole: info.hitRole, hitSubrole: info.hitSubrole, ancestorRoles: info.ancestorRoles, windowFrame: resolvedFrame, windowSubrole: resolvedSubrole, isFullScreen: info.isFullScreen, displayBounds: info.displays) else {
            return nil
        }
        let targetWindow = info.axWindow ?? info.cgWindow.flatMap { findAXWindow(pid: $0.pid, matching: $0.frame) }
        if let targetWindow {
            AXUIElementSetMessagingTimeout(targetWindow, 0.03)
            var settable = DarwinBoolean(false)
            if AXUIElementIsAttributeSettable(targetWindow, kAXPositionAttribute as CFString, &settable) == .success,
               settable.boolValue,
               let origin = cgPoint(attribute(targetWindow, kAXPositionAttribute as CFString)) ?? resolvedFrame?.origin {
                return WindowDragTarget(axWindow: targetWindow, origin: origin, pid: info.cgWindow?.pid)
            }
        }
        return WindowDragTarget(axWindow: nil, origin: resolvedFrame?.origin ?? .zero, pid: info.cgWindow?.pid)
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
