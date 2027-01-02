import Foundation

public enum ClientMessage: Equatable, Sendable {
    case auth(token: String), ping(ts: Double), move(dx: Double, dy: Double, dt: Double)
    case click(button: MouseButton, count: Int), dragStart(button: MouseButton?, clickState: Int?), dragMove(dx: Double, dy: Double, dt: Double), dragEnd
    case scrollStart(hold: Bool), scrollMove(dx: Double, dy: Double), scrollEnd(vx: Double, vy: Double)
    case pinch(direction: PinchDirection), gesture(GestureName), text(String), key(name: String, modifiers: [KeyModifier])
    case settings(sensitivity: Double?, naturalScroll: Bool?, scrollSpeed: Double?), cancel
}
public enum MouseButton: String, Codable, Sendable { case left, right, middle }
public enum PinchDirection: String, Codable, Sendable { case `in`, out }
public enum GestureName: String, Codable, Sendable { case missionControl, appExpose, spaceLeft, spaceRight, showDesktop, launchpad }
public enum KeyModifier: String, Codable, Sendable { case cmd, ctrl, opt, shift }
public struct SystemMetrics: Codable, Equatable, Sendable {
    public let cpuPercent: Int
    public let memPercent: Int
    public let memUsedGB: Double
    public let memTotalGB: Double
    public let swapUsedGB: Double
    public let diskPercent: Int
    public let diskFreeGB: Double

    public init(cpuPercent: Int, memPercent: Int, memUsedGB: Double, memTotalGB: Double, swapUsedGB: Double, diskPercent: Int, diskFreeGB: Double) {
        self.cpuPercent = cpuPercent; self.memPercent = memPercent; self.memUsedGB = memUsedGB; self.memTotalGB = memTotalGB
        self.swapUsedGB = swapUsedGB; self.diskPercent = diskPercent; self.diskFreeGB = diskFreeGB
    }
}

public struct T3QuotaWindow: Codable, Equatable, Sendable {
    public let label: String
    public let remainingPercent: Int
    public init(label: String, remainingPercent: Int) { self.label = label; self.remainingPercent = remainingPercent }
}

public struct T3ModelUsage: Codable, Equatable, Sendable {
    public let name: String
    public let totalTokens: Int64
    public let costUsd: Double
    public init(name: String, totalTokens: Int64, costUsd: Double) { self.name = name; self.totalTokens = totalTokens; self.costUsd = costUsd }
}

public struct T3Metrics: Codable, Equatable, Sendable {
    public let available: Bool
    public let runningThreads: Int
    public let waitingThreads: Int
    public let failedThreads: Int
    public let waitingTitle: String?
    public let quotas: [T3QuotaWindow]
    public let todayCostUsd: Double
    public let topModels: [T3ModelUsage]

    public init(available: Bool, runningThreads: Int, waitingThreads: Int, failedThreads: Int, waitingTitle: String?, quotas: [T3QuotaWindow], todayCostUsd: Double, topModels: [T3ModelUsage]) {
        self.available = available; self.runningThreads = runningThreads; self.waitingThreads = waitingThreads; self.failedThreads = failedThreads
        self.waitingTitle = waitingTitle; self.quotas = quotas; self.todayCostUsd = todayCostUsd; self.topModels = topModels
    }
}

public struct TelemetryPayload: Codable, Equatable, Sendable {
    public let system: SystemMetrics
    public let t3: T3Metrics?
    public init(system: SystemMetrics, t3: T3Metrics? = nil) { self.system = system; self.t3 = t3 }
}

public enum ServerMessage: Equatable, Sendable {
    case authOk(accessibilityGranted: Bool, hostName: String), authError(reason: String), pong(ts: Double)
    case status(accessibilityGranted: Bool, message: String?), replaced(reason: String), error(message: String)
    case telemetry(TelemetryPayload)
    public func data() throws -> Data { try JSONEncoder().encode(Envelope(server: self)) }
}
private struct Envelope: Codable { var v = 1; var type: String; var token: String?; var ts: Double?; var dx: Double?; var dy: Double?; var dt: Double?; var button: String?; var count: Int?; var vx: Double?; var vy: Double?; var direction: String?; var name: String?; var value: String?; var key: String?; var modifiers: [String]?; var sensitivity: Double?; var naturalScroll: Bool?; var scrollSpeed: Double?; var accessibilityGranted: Bool?; var hostName: String?; var reason: String?; var message: String?; var system: SystemMetrics?; var t3: T3Metrics?
    init(server: ServerMessage) {
        switch server {
        case .authOk(let a, let h): type = "authOk"; accessibilityGranted = a; hostName = h
        case .authError(let r): type = "authError"; reason = r
        case .pong(let t): type = "pong"; ts = t
        case .status(let a, let m): type = "status"; accessibilityGranted = a; message = m
        case .replaced(let r): type = "replaced"; reason = r
        case .error(let m): type = "error"; message = m
        case .telemetry(let payload): type = "telemetry"; system = payload.system; t3 = payload.t3
        }
    }
}

public enum ProtocolError: Error, Equatable { case invalidJSON, wrongVersion, invalidMessage(String), nonFinite, outOfRange }
public enum ProtocolCodec {
    public static func decode(_ data: Data) throws -> ClientMessage {
        guard let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any], let v = object["v"] as? Int, v == 1, let type = object["type"] as? String else { throw ProtocolError.wrongVersion }
        func finite(_ key: String, min: Double? = nil, max: Double? = nil) throws -> Double { guard let x = object[key] as? Double, x.isFinite else { throw ProtocolError.nonFinite }; if let min, x < min { throw ProtocolError.outOfRange }; if let max, x > max { throw ProtocolError.outOfRange }; return x }
        func string(_ key: String) throws -> String { guard let s = object[key] as? String else { throw ProtocolError.invalidMessage(key) }; return s }
        switch type {
        case "auth": return .auth(token: try string("token"))
        case "ping": return .ping(ts: try finite("ts"))
        case "move": return .move(dx: clamp(try finite("dx"), -2000, 2000), dy: clamp(try finite("dy"), -2000, 2000), dt: try finite("dt", min: 0.0001, max: 10))
        case "dragMove": return .dragMove(dx: clamp(try finite("dx"), -2000, 2000), dy: clamp(try finite("dy"), -2000, 2000), dt: try finite("dt", min: 0.0001, max: 10))
        case "click":
            guard let b = MouseButton(rawValue: try string("button")) else { throw ProtocolError.invalidMessage("button") }; let c = object["count"] as? Int ?? 1; guard (1...3).contains(c) else { throw ProtocolError.outOfRange }; return .click(button: b, count: c)
        case "dragStart":
            let dragButton = (object["button"] as? String).flatMap { MouseButton(rawValue: $0) }
            if object["button"] != nil && dragButton == nil { throw ProtocolError.invalidMessage("button") }
            let clickState: Int?
            if let raw = object["clickState"] {
                if let num = raw as? NSNumber, CFGetTypeID(num) == CFBooleanGetTypeID() {
                    throw ProtocolError.invalidMessage("clickState")
                }
                guard let value = raw as? Int else { throw ProtocolError.invalidMessage("clickState") }
                guard (1...3).contains(value) else { throw ProtocolError.outOfRange }
                clickState = value
            } else {
                clickState = nil
            }
            return .dragStart(button: dragButton, clickState: clickState)
        case "dragEnd": return .dragEnd
        case "scrollStart":
            let hold: Bool
            if let raw = object["hold"] {
                guard let number = raw as? NSNumber, CFGetTypeID(number) == CFBooleanGetTypeID() else {
                    throw ProtocolError.invalidMessage("hold")
                }
                hold = number.boolValue
            } else {
                hold = false
            }
            return .scrollStart(hold: hold)
        case "scrollMove": return .scrollMove(dx: clamp(try finite("dx"), -2000, 2000), dy: clamp(try finite("dy"), -2000, 2000))
        case "scrollEnd": return .scrollEnd(vx: clamp(try finite("vx"), -15000, 15000), vy: clamp(try finite("vy"), -15000, 15000))
        case "pinch": guard let d = PinchDirection(rawValue: try string("direction")) else { throw ProtocolError.invalidMessage("direction") }; return .pinch(direction: d)
        case "gesture": guard let g = GestureName(rawValue: try string("name")) else { throw ProtocolError.invalidMessage("name") }; return .gesture(g)
        case "text": let s = try string("value"); guard s.count <= 512 else { throw ProtocolError.outOfRange }; return .text(s)
        case "key":
            let mods = (object["modifiers"] as? [String] ?? []).compactMap(KeyModifier.init(rawValue:)); guard mods.count == (object["modifiers"] as? [String] ?? []).count else { throw ProtocolError.invalidMessage("modifiers") }; let key = try string("key"); guard validKeys.contains(key.lowercased()) else { throw ProtocolError.invalidMessage("key") }; return .key(name: key, modifiers: mods)
        case "settings":
            let sensitivity = try tryOptional(object, "sensitivity", range: (0.1, 10)); let speed = try tryOptional(object, "scrollSpeed", range: (0.1, 10)); return .settings(sensitivity: sensitivity, naturalScroll: object["naturalScroll"] as? Bool, scrollSpeed: speed)
        case "cancel": return .cancel
        default: throw ProtocolError.invalidMessage(type)
        }
    }
    private static func clamp(_ value: Double, _ min: Double, _ max: Double) -> Double { Swift.min(Swift.max(value, min), max) }
    private static let validKeys: Set<String> = Set(["enter", "backspace", "delete", "escape", "tab", "space", "up", "down", "left", "right", "home", "end", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "plus", "minus", "volumeup", "volumedown", "mute", "playpause", "f11"])
    private static func tryOptional(_ obj: [String: Any], _ key: String, range: (Double, Double)) throws -> Double? { guard let value = obj[key] else { return nil }; guard let x = value as? Double, x.isFinite else { throw ProtocolError.nonFinite }; return clamp(x, range.0, range.1) }
}
