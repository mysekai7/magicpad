import Foundation
import CoreGraphics
import ApplicationServices

public protocol TitlebarDetecting: Sendable {
    func isOverDraggableTitlebar(at point: CGPoint) -> Bool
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
        if displayBounds.contains(where: { display in
            windowFrame.minX <= display.minX + 1 &&
            windowFrame.minY <= display.minY + 1 &&
            windowFrame.width >= display.width - 2 &&
            windowFrame.height >= display.height - 2
        }) {
            return false
        }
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
    private let messagingTimeout: Float = 0.05

    public init() {
        systemWide = AXUIElementCreateSystemWide()
        AXUIElementSetMessagingTimeout(systemWide, messagingTimeout)
    }

    public func isOverDraggableTitlebar(at point: CGPoint) -> Bool {
        // CGWindowList is fast and still identifies Electron/Chromium windows
        // when their accessibility tree does not expose AXWindow consistently.
        let cgWindowFrame = frontmostWindowFrame(containing: point)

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

        return TitlebarDetector.shouldDragWindow(
            point: point,
            hitRole: hitRole,
            hitSubrole: hitSubrole,
            ancestorRoles: ancestorRoles,
            windowFrame: axWindowFrame ?? cgWindowFrame,
            windowSubrole: windowSubrole ?? (hitRole == "AXDesktop" ? "AXDesktop" : nil),
            isFullScreen: isFullScreen,
            displayBounds: activeDisplayBounds()
        )
    }

    private func frontmostWindowFrame(containing point: CGPoint) -> CGRect? {
        guard let windows = CGWindowListCopyWindowInfo(
            [.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID
        ) as? [[String: Any]] else { return nil }
        for info in windows {
            guard let layer = info[kCGWindowLayer as String] as? NSNumber, layer.intValue == 0,
                  let alpha = info[kCGWindowAlpha as String] as? NSNumber, alpha.doubleValue > 0,
                  let bounds = info[kCGWindowBounds as String] as? [String: Any],
                  let rect = CGRect(dictionaryRepresentation: bounds as CFDictionary),
                  rect.contains(point) else { continue }
            return rect
        }
        return nil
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
