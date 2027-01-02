import Foundation
import Network
import AppKit
import CoreGraphics
import Darwin

struct ServerPowerGate {
    private(set) var isSleeping = false

    mutating func handleWillSleep() -> Bool {
        guard !isSleeping else { return false }
        isSleeping = true
        return true
    }

    mutating func handleDidWake(anyDisplayAwake: Bool) -> Bool {
        guard anyDisplayAwake else { return false }
        return handleScreensDidWake()
    }

    mutating func handleScreensDidWake() -> Bool {
        guard isSleeping else { return false }
        isSleeping = false
        return true
    }
}

enum DisplayPower {
    static func anyDisplayAwake() -> Bool {
        var count: UInt32 = 0
        guard CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 else { return false }
        var displays = [CGDirectDisplayID](repeating: 0, count: Int(count))
        guard CGGetActiveDisplayList(count, &displays, &count) == .success, count > 0 else { return false }
        return displays.prefix(Int(count)).contains { CGDisplayIsAsleep($0) == 0 }
    }
}

final class USBLinkNudger {
    private let interfaces: () -> [NetworkInterfaceInfo]
    private let now: () -> TimeInterval
    private let send: () -> Void
    private var lastClientNudge: TimeInterval?

    init(
        interfaces: @escaping () -> [NetworkInterfaceInfo] = { NetworkInterfaces.discover(activeOnly: true) },
        now: @escaping () -> TimeInterval = { ProcessInfo.processInfo.systemUptime },
        send: @escaping () -> Void = USBLinkNudger.sendDatagram
    ) {
        self.interfaces = interfaces
        self.now = now
        self.send = send
    }

    func nudge() {
        guard interfaces().contains(where: { $0.address.hasPrefix("192.168.15.") }) else { return }
        send()
    }

    static func normalizeAddress(_ raw: String) -> String {
        var host = raw.lowercased()
        if let pct = host.firstIndex(of: "%") {
            host = String(host[..<pct])
        }
        if host.hasPrefix("::ffff:") {
            host = String(host.dropFirst("::ffff:".count))
        }
        return host
    }

    func clientAuthenticated(remoteAddress: String) {
        let normalized = Self.normalizeAddress(remoteAddress)
        guard !normalized.hasPrefix("192.168.15."),
              interfaces().contains(where: { $0.address.hasPrefix("192.168.15.") }) else { return }
        let current = now()
        guard lastClientNudge.map({ current - $0 >= 30 }) ?? true else { return }
        lastClientNudge = current
        send()
    }

    private static func sendDatagram() {
        let fd = socket(AF_INET, SOCK_DGRAM, 0)
        guard fd >= 0 else { return }
        defer { close(fd) }
        let flags = fcntl(fd, F_GETFL)
        guard flags >= 0, fcntl(fd, F_SETFL, flags | O_NONBLOCK) == 0 else { return }
        var address = sockaddr_in()
        address.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        address.sin_family = sa_family_t(AF_INET)
        address.sin_port = in_port_t(8765).bigEndian
        guard inet_pton(AF_INET, "192.168.15.244", &address.sin_addr) == 1 else { return }
        var byte: UInt8 = 0
        _ = withUnsafePointer(to: &address) { pointer in
            pointer.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                sendto(fd, &byte, 1, 0, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
    }
}

public struct SessionSnapshot: Equatable, Sendable {
    public let connected: Bool
    public let accessibilityGranted: Bool
    public init(connected: Bool, accessibilityGranted: Bool) {
        self.connected = connected
        self.accessibilityGranted = accessibilityGranted
    }
}

public final class SessionController: @unchecked Sendable {
    public protocol Client: AnyObject, Sendable {
        func send(_ message: ServerMessage)
        func close()
        func didAuthenticate()
    }

    private let queue = DispatchQueue(label: "magicpad.sessions")
    private let token: String
    private let input: InputInjecting
    private let now: () -> Date
    private let onStateChange: (@Sendable (SessionSnapshot) -> Void)?
    private weak var holder: Client?
    private var lastActivity = Date.distantPast
    private var accessibilityState = false
    private var suspended = false

    public init(
        token: String,
        input: InputInjecting,
        now: @escaping () -> Date = Date.init,
        onStateChange: (@Sendable (SessionSnapshot) -> Void)? = nil
    ) {
        self.token = token
        self.input = input
        self.now = now
        self.onStateChange = onStateChange
        self.accessibilityState = input.isAccessibilityGranted(prompt: false)
    }

    private func notifyStateLocked() {
        onStateChange?(SessionSnapshot(connected: holder != nil, accessibilityGranted: accessibilityState))
    }

    public func receive(_ client: Client, message: ClientMessage) {
        queue.async {
            switch message {
            case .auth(let value):
                guard !self.suspended else { client.close(); return }
                guard TokenStore.constantTimeEquals(value, self.token) else {
                    client.send(.authError(reason: "invalid token"))
                    client.close()
                    return
                }
                if let old = self.holder, old !== client {
                    self.input.releaseAll()
                    old.send(.replaced(reason: "new controller connected"))
                    old.close()
                }
                self.holder = client
                self.lastActivity = self.now()
                self.accessibilityState = self.input.isAccessibilityGranted(prompt: false)
                client.didAuthenticate()
                client.send(.authOk(accessibilityGranted: self.accessibilityState, hostName: Host.current().localizedName ?? "Mac"))
                self.notifyStateLocked()

            case .ping(let ts):
                guard self.holder === client else { return }
                self.lastActivity = self.now()
                client.send(.pong(ts: ts))

            default:
                guard self.holder === client else { return }
                self.lastActivity = self.now()
                self.dispatch(message)
            }
        }
    }

    public func disconnect(_ client: Client) {
        queue.async {
            guard self.holder === client else { return }
            self.input.releaseAll()
            self.holder = nil
            self.notifyStateLocked()
        }
    }

    public func sendTelemetry(_ payload: TelemetryPayload) {
        queue.async {
            self.holder?.send(.telemetry(payload))
        }
    }

    public func heartbeat() {
        queue.async {
            let granted = self.input.isAccessibilityGranted(prompt: false)
            var stateChanged = false
            if granted != self.accessibilityState {
                if !granted { self.input.releaseAll() }
                self.holder?.send(.status(
                    accessibilityGranted: granted,
                    message: granted ? nil : "Accessibility permission was revoked"
                ))
                self.accessibilityState = granted
                stateChanged = true
            }

            if let holder = self.holder, self.now().timeIntervalSince(self.lastActivity) > 12 {
                self.input.releaseAll()
                holder.send(.status(accessibilityGranted: granted, message: "heartbeat timeout"))
                holder.close()
                self.holder = nil
                stateChanged = true
            }

            if stateChanged {
                self.notifyStateLocked()
            }
        }
    }

    public func disconnectCurrent() {
        queue.sync {
            self.suspended = true
            self.input.releaseAll()
            self.holder?.close()
            self.holder = nil
            self.notifyStateLocked()
        }
    }

    public func resume() {
        queue.sync { self.suspended = false }
    }

    public func stop() {
        queue.sync {
            self.input.releaseAll()
            self.holder?.close()
            self.holder = nil
            self.notifyStateLocked()
        }
    }

    private func dispatch(_ message: ClientMessage) {
        switch message {
        case .auth, .ping: break
        case .move(let x, let y, let dt): input.move(dx: x, dy: y, dt: dt)
        case .click(let b, let c): input.click(button: b, count: c)
        case .dragStart(let b, let clickState): input.dragStart(button: b, clickState: clickState)
        case .dragMove(let x, let y, let dt): input.dragMove(dx: x, dy: y, dt: dt)
        case .dragEnd: input.dragEnd()
        case .scrollStart(let hold): input.scrollStart(hold: hold)
        case .scrollMove(let x, let y): input.scrollMove(dx: x, dy: y)
        case .scrollEnd(let x, let y): input.scrollEnd(vx: x, vy: y)
        case .pinch(let d): input.pinch(direction: d)
        case .gesture(let g): input.gesture(g)
        case .text(let s): input.text(s)
        case .key(let k, let mods): input.key(name: k, modifiers: mods)
        case .settings(let s, let n, let speed): input.updateSettings(sensitivity: s, naturalScroll: n, scrollSpeed: speed)
        case .cancel: input.releaseAll()
        }
    }
}

extension SessionController.Client {
    public func didAuthenticate() {}
}

private final class TelemetrySinkBox: @unchecked Sendable {
    weak var sessions: SessionController?
    var onTelemetry: (@Sendable (TelemetryPayload) -> Void)?
}

public final class MagicPadServer: @unchecked Sendable {
    private let listener: NWListener
    private let port: UInt16
    private let queue = DispatchQueue(label: "magicpad.server")
    private let sessions: SessionController
    private let telemetryPoller: TelemetryPoller?
    private let telemetrySinkBox: TelemetrySinkBox?
    private var watchdog: DispatchSourceTimer?
    private var running = false
    private var powerGate = ServerPowerGate()
    private let nudger = USBLinkNudger()
    private var wakeNudges: [DispatchWorkItem] = []
    private var observers: [NSObjectProtocol] = []
    private var connections: [UUID: NWConnection] = [:]

    public init(
        config: MagicPadConfig,
        token: String,
        inputEngine: InputInjecting = CGInputEngine(),
        onStateChange: (@Sendable (SessionSnapshot) -> Void)? = nil,
        onTelemetry: (@Sendable (TelemetryPayload) -> Void)? = nil
    ) throws {
        let tcp = NWProtocolTCP.Options()
        tcp.noDelay = true
        let parameters = NWParameters(tls: nil, tcp: tcp)
        parameters.allowLocalEndpointReuse = true
        guard let port = NWEndpoint.Port(rawValue: config.port) else { throw ConfigError.invalidPort }
        self.port = config.port
        if config.host != "0.0.0.0" && config.host != "::" {
            parameters.requiredLocalEndpoint = .hostPort(host: NWEndpoint.Host(config.host), port: port)
            listener = try NWListener(using: parameters)
        } else {
            listener = try NWListener(using: parameters, on: port)
        }
        let sinkBox = TelemetrySinkBox()
        let poller: TelemetryPoller? = config.noTelemetry ? nil : TelemetryPoller { [weak sinkBox] payload in
            sinkBox?.sessions?.sendTelemetry(payload)
            sinkBox?.onTelemetry?(payload)
        }
        sessions = SessionController(token: token, input: inputEngine, onStateChange: { snapshot in
            onStateChange?(snapshot)
            if snapshot.connected {
                poller?.setConnected(true)
                poller?.resendCurrent()
            } else {
                poller?.setConnected(false)
            }
        })
        sinkBox.sessions = sessions
        sinkBox.onTelemetry = onTelemetry
        telemetryPoller = poller
        telemetrySinkBox = poller == nil ? nil : sinkBox
        listener.newConnectionHandler = { [weak self] connection in self?.accept(connection) }
    }

    public func start() {
        queue.sync {
            guard !running else { return }
            running = true
            let center = NSWorkspace.shared.notificationCenter
            observers = [
                center.addObserver(forName: NSWorkspace.willSleepNotification, object: nil, queue: nil) { [weak self] _ in self?.handleWillSleep() },
                center.addObserver(forName: NSWorkspace.didWakeNotification, object: nil, queue: nil) { [weak self] _ in self?.handleDidWake() },
                center.addObserver(forName: NSWorkspace.screensDidWakeNotification, object: nil, queue: nil) { [weak self] _ in self?.handleScreensDidWake() }
            ]
            listener.start(queue: queue)
            let timer = DispatchSource.makeTimerSource(queue: queue)
            timer.schedule(deadline: .now() + 2, repeating: .seconds(2))
            timer.setEventHandler { [weak self] in self?.sessions.heartbeat() }
            watchdog = timer
            timer.resume()
        }
    }

    public func stop() {
        queue.sync {
            guard running else { return }
            running = false
            for observer in observers { NSWorkspace.shared.notificationCenter.removeObserver(observer) }
            observers.removeAll()
            cancelWakeNudges()
            watchdog?.cancel()
            watchdog = nil
            listener.cancel()
            for connection in connections.values { connection.cancel() }
            connections.removeAll()
            sessions.stop()
            telemetryPoller?.stop()
        }
    }

    public func handleWillSleep() {
        queue.async {
            guard self.running else { return }
            self.cancelWakeNudges()
            guard self.powerGate.handleWillSleep() else { return }
            self.sessions.disconnectCurrent()
            for connection in self.connections.values { connection.cancel() }
            self.connections.removeAll()
        }
    }

    public func handleDidWake() {
        queue.async {
            guard self.running else { return }
            if self.powerGate.handleDidWake(anyDisplayAwake: DisplayPower.anyDisplayAwake()) {
                self.didResume()
            }
        }
    }

    public func handleScreensDidWake() {
        queue.async {
            guard self.running else { return }
            if self.powerGate.handleScreensDidWake() { self.didResume() }
        }
    }

    private func didResume() {
        sessions.resume()
        for delay in [0.5, 2.5] {
            let work = DispatchWorkItem { [weak self] in self?.nudger.nudge() }
            wakeNudges.append(work)
            queue.asyncAfter(deadline: .now() + delay, execute: work)
        }
    }

    private func cancelWakeNudges() {
        wakeNudges.forEach { $0.cancel() }
        wakeNudges.removeAll()
    }

    private func accept(_ connection: NWConnection) {
        guard !powerGate.isSleeping else { connection.cancel(); return }
        let id = UUID()
        connections[id] = connection
        connection.stateUpdateHandler = { [weak self] state in
            switch state {
            case .cancelled, .failed: self?.connections.removeValue(forKey: id)
            default: break
            }
        }
        connection.start(queue: queue)
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + .seconds(5))
        timer.setEventHandler { [weak connection] in connection?.cancel() }
        timer.resume()
        receiveHTTP(connection, buffer: Data(), timeout: timer)
    }

    private func receiveHTTP(_ connection: NWConnection, buffer: Data, timeout: DispatchSourceTimer) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: HTTPParser.maxHeaderBytes) { [weak self, timeout] data, _, complete, error in
            guard let self else { return }
            guard error == nil else {
                timeout.cancel()
                connection.cancel()
                return
            }
            var next = buffer
            next.append(data ?? Data())
            if next.count > HTTPParser.maxHeaderBytes {
                timeout.cancel()
                self.sendHTTPError(connection, status: "431 Request Header Fields Too Large")
            } else if next.range(of: Data([13, 10, 13, 10])) != nil || complete {
                timeout.cancel()
                self.handleHTTP(connection, data: next)
            } else {
                self.receiveHTTP(connection, buffer: next, timeout: timeout)
            }
        }
    }

    private func handleHTTP(_ connection: NWConnection, data: Data) {
        guard !powerGate.isSleeping else { connection.cancel(); return }
        do {
            let request = try HTTPParser.parse(data)
            if request.path == "/ws" {
                let localHostName = ProcessInfo.processInfo.hostName.lowercased()
                let hosts = Set(NetworkInterfaces.discover().map(\.address) + ["localhost", "127.0.0.1", localHostName])
                let accept = try WebSocketUpgrade.accept(for: request, allowedHosts: hosts, expectedPort: port)
                let response = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: \(accept)\r\n\r\n"
                let session = SocketClient(connection: connection, sessions: sessions, queue: queue) { [weak self, weak connection] in
                    guard let self, let connection, !self.powerGate.isSleeping,
                          case .hostPort(let host, _) = connection.endpoint else { return }
                    self.nudger.clientAuthenticated(remoteAddress: "\(host)")
                }
                connection.send(content: Data(response.utf8), completion: .contentProcessed { _ in session.start() })
                return
            }

            sendHTTPError(connection, status: "404 Not Found")
        } catch let error as HTTPParseError {
            let status = error == .methodNotAllowed ? "405 Method Not Allowed" : (error == .tooLarge ? "431 Request Header Fields Too Large" : "400 Bad Request")
            sendHTTPError(connection, status: status)
        } catch let error as UpgradeError {
            sendHTTPError(connection, status: error == .forbidden ? "403 Forbidden" : "400 Bad Request")
        } catch {
            sendHTTPError(connection, status: "404 Not Found")
        }
    }

    private func sendHTTPError(_ connection: NWConnection, status: String) {
        connection.send(content: Data("HTTP/1.1 \(status)\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".utf8), completion: .contentProcessed { _ in connection.cancel() })
    }
}

private final class SocketClient: SessionController.Client, @unchecked Sendable {
    private let connection: NWConnection
    private let sessions: SessionController
    private let queue: DispatchQueue
    private let onAuthenticated: () -> Void
    private var parser = WebSocketFrameParser()
    private var authenticated = false
    private var authTimer: DispatchSourceTimer?
    private var closed = false
    private var selfRetain: SocketClient?

    init(connection: NWConnection, sessions: SessionController, queue: DispatchQueue, onAuthenticated: @escaping () -> Void) {
        self.connection = connection
        self.sessions = sessions
        self.queue = queue
        self.onAuthenticated = onAuthenticated
    }

    func start() {
        dispatchPrecondition(condition: .onQueue(queue))
        selfRetain = self
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + .seconds(5))
        timer.setEventHandler { [weak self] in
            guard let self, !self.authenticated else { return }
            self.terminate(closeCode: 1008)
        }
        authTimer = timer
        timer.resume()
        receive()
    }

    func didAuthenticate() {
        queue.async {
            guard !self.closed else { return }
            self.authenticated = true
            self.onAuthenticated()
            self.authTimer?.cancel()
            self.authTimer = nil
        }
    }

    func send(_ message: ServerMessage) {
        queue.async {
            guard !self.closed, let payload = try? message.data() else { return }
            self.connection.send(content: WebSocketEncoder.text(String(decoding: payload, as: UTF8.self)), completion: .contentProcessed { _ in })
        }
    }

    func close() {
        queue.async { self.terminate(closeCode: 1000) }
    }

    private func receive() {
        dispatchPrecondition(condition: .onQueue(queue))
        guard !closed else { return }
        connection.receive(minimumIncompleteLength: 1, maximumLength: 16_384) { [weak self] data, _, complete, error in
            guard let self else { return }
            self.queue.async {
                guard !self.closed else { return }
                if error != nil || complete {
                    self.terminate(closeCode: nil)
                    return
                }
                guard let data else {
                    self.terminate(closeCode: nil)
                    return
                }
                for event in self.parser.append(data) {
                    switch event {
                    case .text(let string):
                        guard let decoded = string.data(using: .utf8) else {
                            self.terminate(closeCode: 1007)
                            return
                        }
                        guard let message = try? ProtocolCodec.decode(decoded) else {
                            self.terminate(closeCode: 1002)
                            return
                        }
                        self.sessions.receive(self, message: message)
                    case .ping(let payload):
                        self.connection.send(content: WebSocketEncoder.pong(payload), completion: .contentProcessed { _ in })
                    case .close:
                        self.terminate(closeCode: nil)
                        return
                    case .protocolError(let code):
                        self.terminate(closeCode: code)
                        return
                    case .messageTooBig:
                        self.terminate(closeCode: 1009)
                        return
                    case .invalidUTF8:
                        self.terminate(closeCode: 1007)
                        return
                    case .pong:
                        break
                    }
                }
                self.receive()
            }
        }
    }

    private func terminate(closeCode: UInt16?) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard !closed else { return }
        closed = true
        authTimer?.cancel()
        authTimer = nil
        sessions.disconnect(self)
        let conn = connection
        let q = queue
        selfRetain = nil
        if let closeCode {
            let cancelState = CancelOnce(conn)
            conn.send(content: WebSocketEncoder.close(code: closeCode), completion: .contentProcessed { _ in
                q.async { cancelState.cancel() }
            })
            q.asyncAfter(deadline: .now() + .milliseconds(250)) { cancelState.cancel() }
        } else {
            conn.cancel()
        }
    }
}

private final class CancelOnce: @unchecked Sendable {
    private let connection: NWConnection
    private var done = false
    init(_ connection: NWConnection) { self.connection = connection }
    func cancel() {
        guard !done else { return }
        done = true
        connection.cancel()
    }
}
