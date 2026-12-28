import Foundation
import Network
import AppKit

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
        case .threeStart: input.threeStart()
        case .threeMove(let x, let y, let dt): input.threeMove(dx: x, dy: y, dt: dt)
        case .threeEnd: input.threeEnd()
        case .scrollStart: input.scrollStart()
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
    private let webRoot: URL
    private let telemetryPoller: TelemetryPoller?
    private let telemetrySinkBox: TelemetrySinkBox?
    private var watchdog: DispatchSourceTimer?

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
        webRoot = Bundle.module.url(forResource: "Web", withExtension: nil) ?? Bundle.module.resourceURL!.appendingPathComponent("Web")
        listener.newConnectionHandler = { [weak self] connection in self?.accept(connection) }
    }

    public func start() {
        listener.start(queue: queue)
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + 2, repeating: .seconds(2))
        timer.setEventHandler { [weak self] in self?.sessions.heartbeat() }
        watchdog = timer
        timer.resume()
    }

    public func stop() {
        watchdog?.cancel()
        watchdog = nil
        listener.cancel()
        sessions.stop()
        telemetryPoller?.stop()
    }

    private func accept(_ connection: NWConnection) {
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
        do {
            let request = try HTTPParser.parse(data)
            if request.path == "/ws" {
                let localHostName = ProcessInfo.processInfo.hostName.lowercased()
                let hosts = Set(NetworkInterfaces.discover().map(\.address) + ["localhost", "127.0.0.1", localHostName])
                let accept = try WebSocketUpgrade.accept(for: request, allowedHosts: hosts, expectedPort: port)
                let response = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: \(accept)\r\n\r\n"
                let session = SocketClient(connection: connection, sessions: sessions, queue: queue)
                connection.send(content: Data(response.utf8), completion: .contentProcessed { _ in session.start() })
                return
            }

            let path = request.path == "/" ? "/index.html" : request.path
            let relative = path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
            let file = webRoot.appendingPathComponent(relative).standardizedFileURL
            guard file.path.hasPrefix(webRoot.standardizedFileURL.path + "/") else { throw HTTPParseError.malformed }
            let body = try Data(contentsOf: file)
            let contentType: String
            switch file.pathExtension {
            case "html": contentType = "text/html; charset=utf-8"
            case "js": contentType = "text/javascript"
            case "css": contentType = "text/css"
            case "json": contentType = "application/json"
            case "svg": contentType = "image/svg+xml"
            default: contentType = "application/octet-stream"
            }
            let head = "HTTP/1.1 200 OK\r\nContent-Type: \(contentType)\r\nCache-Control: no-store\r\nContent-Length: \(body.count)\r\nConnection: close\r\n\r\n"
            connection.send(content: Data(head.utf8) + body, completion: .contentProcessed { _ in connection.cancel() })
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
    private var parser = WebSocketFrameParser()
    private var authenticated = false
    private var authTimer: DispatchSourceTimer?
    private var closed = false
    private var selfRetain: SocketClient?

    init(connection: NWConnection, sessions: SessionController, queue: DispatchQueue) {
        self.connection = connection
        self.sessions = sessions
        self.queue = queue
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
