import Foundation
import CoreGraphics

public enum ThreeFingerAction: Equatable, Sendable {
    case dragStart
    case dragMove(dx: Double, dy: Double, dt: Double)
    case dragEnd
    case gesture(GestureName)
}

public final class ThreeFingerRouter: @unchecked Sendable {
    public enum State: Equatable, Sendable {
        case inactive
        case dragging
        case swiping(sumX: Double, sumY: Double, fired: Bool)
    }

    public private(set) var state: State = .inactive
    private let titlebarDetector: TitlebarDetecting

    public init(titlebarDetector: TitlebarDetecting = AXTitlebarDetector()) {
        self.titlebarDetector = titlebarDetector
    }

    @discardableResult
    public func threeStart(at point: CGPoint, canStartDrag: Bool = true) -> [ThreeFingerAction] {
        guard canStartDrag else {
            state = .inactive
            return []
        }
        if titlebarDetector.isOverDraggableTitlebar(at: point) {
            state = .dragging
            return [.dragStart]
        }
        state = .swiping(sumX: 0, sumY: 0, fired: false)
        return []
    }

    @discardableResult
    public func threeMove(dx: Double, dy: Double, dt: Double) -> [ThreeFingerAction] {
        switch state {
        case .inactive:
            return []
        case .dragging:
            return [.dragMove(dx: dx, dy: dy, dt: dt)]
        case let .swiping(sumX, sumY, fired):
            guard !fired else { return [] }
            let nextX = sumX + dx
            let nextY = sumY + dy
            guard hypot(nextX, nextY) >= 120 else {
                state = .swiping(sumX: nextX, sumY: nextY, fired: false)
                return []
            }
            let gesture: GestureName
            if abs(nextX) > abs(nextY) {
                gesture = nextX < 0 ? .spaceRight : .spaceLeft
            } else {
                gesture = nextY < 0 ? .missionControl : .appExpose
            }
            state = .swiping(sumX: nextX, sumY: nextY, fired: true)
            return [.gesture(gesture)]
        }
    }

    @discardableResult
    public func threeEnd() -> [ThreeFingerAction] {
        let actions: [ThreeFingerAction] = state == .dragging ? [.dragEnd] : []
        state = .inactive
        return actions
    }

    public func reset() {
        state = .inactive
    }
}
