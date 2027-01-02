import CoreGraphics
import Foundation

public enum DisplayGeometry {
    public static func clampToDisplays(_ target: CGPoint, displays: [CGRect]) -> CGPoint {
        guard !displays.isEmpty else { return target }
        if displays.contains(where: { $0.contains(target) }) { return target }
        return displays.map { rect in CGPoint(x: min(max(target.x, rect.minX), rect.maxX), y: min(max(target.y, rect.minY), rect.maxY)) }.min { a, b in distance(target, a) < distance(target, b) } ?? target
    }
    private static func distance(_ a: CGPoint, _ b: CGPoint) -> CGFloat { let x = a.x - b.x, y = a.y - b.y; return x*x + y*y }
}
public struct PointerPhysics: Sendable {
    public private(set) var remX = 0.0, remY = 0.0
    private var smoothedSpeed = 0.0
    private var hasSpeed = false
    private var lastEventAt: Date?
    public init() {}
    public mutating func apply(dx: Double, dy: Double, dt: Double, sensitivity: Double = 1.3) -> CGPoint {
        let safeDT = max(dt, 0.001)
        let rawSpeed = hypot(dx, dy) / safeDT
        let speed: Double
        if !hasSpeed || rawSpeed == 0 {
            speed = rawSpeed
            hasSpeed = rawSpeed > 0
        } else {
            speed = smoothedSpeed * 0.65 + rawSpeed * 0.35
        }
        smoothedSpeed = speed
        let normalized = min(speed / 2200.0, 1.0)
        let gain = (0.92 + 2.28 * (normalized * normalized * (3 - 2 * normalized))) * min(max(sensitivity, 0.5), 3.0) / 1.3
        remX += dx * gain; remY += dy * gain
        let out = CGPoint(x: remX.rounded(.towardZero), y: remY.rounded(.towardZero)); remX -= out.x; remY -= out.y; return out
    }
    public mutating func resetIfStale(now: Date, threshold: TimeInterval = 0.08) {
        if let lastEventAt, (now < lastEventAt || now.timeIntervalSince(lastEventAt) > threshold) {
            smoothedSpeed = 0
            hasSpeed = false
        }
        lastEventAt = now
    }
    public mutating func reset() { remX = 0; remY = 0; smoothedSpeed = 0; hasSpeed = false; lastEventAt = nil }
}
