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
    private static let rejectedRoles: Set<String> = [
        "AXButton", "AXPopUpButton", "AXMenuButton", "AXCheckBox",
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
        guard !isFullScreen else { return false }
        guard let windowFrame, windowSubrole != "AXDesktop" else { return false }
        if displayBounds.contains(where: { d in
            windowFrame.minX <= d.minX + 1 &&
            windowFrame.minY <= d.minY + 1 &&
            windowFrame.width >= d.width - 2 &&
            windowFrame.height >= d.height - 2
        }) {
            return false
        }
        guard !trafficLightSubroles.contains(hitSubrole ?? ""),
              !rejectedRoles.contains(hitRole ?? ""),
              !ancestorRoles.contains(where: { rejectedRoles.contains($0) }) else {
            return false
        }
        if hitRole == "AXTitleBar" || hitRole == "AXToolbar" || ancestorRoles.contains(where: { $0 == "AXTitleBar" || $0 == "AXToolbar" }) {
            return true
        }
        return point.x >= windowFrame.minX && point.x <= windowFrame.maxX &&
            point.y >= windowFrame.minY && point.y <= windowFrame.minY + 48
    }
}

public final class AXTitlebarDetector: TitlebarDetecting, @unchecked Sendable {
    private let systemWide: AXUIElement

    public init() {
        systemWide = AXUIElementCreateSystemWide()
        AXUIElementSetMessagingTimeout(systemWide, 0.08)
    }

    public func isOverDraggableTitlebar(at point: CGPoint) -> Bool {
        AXUIElementSetMessagingTimeout(systemWide, 0.08)
        var element: AXUIElement?
        guard AXUIElementCopyElementAtPosition(systemWide, Float(point.x), Float(point.y), &element) == .success,
              let element else { return false }
        AXUIElementSetMessagingTimeout(element, 0.08)

        let hitRole = attribute(element, kAXRoleAttribute as CFString) as? String
        let hitSubrole = attribute(element, kAXSubroleAttribute as CFString) as? String
        var ancestorRoles = [String]()
        var window: AXUIElement?
        var current: AXUIElement? = element

        for _ in 0..<8 {
            guard let node = current else { break }
            AXUIElementSetMessagingTimeout(node, 0.08)
            if let role = attribute(node, kAXRoleAttribute as CFString) as? String {
                ancestorRoles.append(role)
                if role == kAXWindowRole as String {
                    window = node
                    break
                }
            }
            if window == nil { window = axElement(attribute(node, kAXWindowAttribute as CFString)) }
            current = axElement(attribute(node, kAXParentAttribute as CFString))
        }
        if window == nil { window = axElement(attribute(element, kAXWindowAttribute as CFString)) }
        guard let window else { return false }
        AXUIElementSetMessagingTimeout(window, 0.08)

        let position = cgPoint(attribute(window, kAXPositionAttribute as CFString))
        let size = cgSize(attribute(window, kAXSizeAttribute as CFString))
        let frame = position.flatMap { p in size.map { value in CGRect(origin: p, size: value) } }
        let windowSubrole = attribute(window, kAXSubroleAttribute as CFString) as? String
        let fullScreen = (attribute(window, "AXFullScreen" as CFString) as? NSNumber)?.boolValue ?? false
        return TitlebarDetector.shouldDragWindow(
            point: point,
            hitRole: hitRole,
            hitSubrole: hitSubrole,
            ancestorRoles: ancestorRoles,
            windowFrame: frame,
            windowSubrole: windowSubrole,
            isFullScreen: fullScreen,
            displayBounds: activeDisplayBounds()
        )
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
        return (value as! AXUIElement)
    }

    private func attribute(_ element: AXUIElement, _ name: CFString) -> CFTypeRef? {
        var value: CFTypeRef?
        guard AXUIElementCopyAttributeValue(element, name, &value) == .success else { return nil }
        return value
    }

    private func cgPoint(_ value: CFTypeRef?) -> CGPoint? {
        guard let value, CFGetTypeID(value) == AXValueGetTypeID(), AXValueGetType(value as! AXValue) == .cgPoint else { return nil }
        var result = CGPoint.zero
        return AXValueGetValue(value as! AXValue, .cgPoint, &result) ? result : nil
    }

    private func cgSize(_ value: CFTypeRef?) -> CGSize? {
        guard let value, CFGetTypeID(value) == AXValueGetTypeID(), AXValueGetType(value as! AXValue) == .cgSize else { return nil }
        var result = CGSize.zero
        return AXValueGetValue(value as! AXValue, .cgSize, &result) ? result : nil
    }
}
