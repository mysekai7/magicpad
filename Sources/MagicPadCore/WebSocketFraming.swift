import Foundation
import CryptoKit

public struct HTTPRequestHead: Equatable, Sendable {
    public let method: String
    public let path: String
    public let headers: [String: String]

    public func header(_ name: String) -> String? { headers[name.lowercased()] }
}

public enum HTTPParseError: Error, Equatable {
    case incomplete
    case tooLarge
    case malformed
    case methodNotAllowed
}

public enum HTTPParser {
    public static let maxHeaderBytes = 16_384

    public static func parse(_ data: Data) throws -> HTTPRequestHead {
        guard data.count <= maxHeaderBytes else { throw HTTPParseError.tooLarge }
        guard let end = data.range(of: Data([13, 10, 13, 10])) else { throw HTTPParseError.incomplete }
        guard let text = String(data: data[..<end.lowerBound], encoding: .utf8) else { throw HTTPParseError.malformed }
        let lines = text.components(separatedBy: "\r\n")
        guard let first = lines.first else { throw HTTPParseError.malformed }
        let parts = first.split(separator: " ")
        guard parts.count == 3, parts[2].hasPrefix("HTTP/") else { throw HTTPParseError.malformed }
        guard parts[0] == "GET" else { throw HTTPParseError.methodNotAllowed }

        var headers = [String: String]()
        for line in lines.dropFirst() {
            guard !line.isEmpty, let colon = line.firstIndex(of: ":") else { throw HTTPParseError.malformed }
            let name = String(line[..<colon]).trimmingCharacters(in: .whitespaces).lowercased()
            let value = String(line[line.index(after: colon)...]).trimmingCharacters(in: .whitespaces)
            headers[name] = value
        }
        return HTTPRequestHead(method: String(parts[0]), path: String(parts[1]), headers: headers)
    }
}

public enum UpgradeError: Error, Equatable { case forbidden, badRequest }

public enum WebSocketUpgrade {
    public static func accept(
        for request: HTTPRequestHead,
        allowedHosts: Set<String>,
        expectedPort: UInt16 = 8765
    ) throws -> String {
        guard request.path == "/ws",
              request.header("upgrade")?.lowercased() == "websocket",
              request.header("connection")?.lowercased()
                .split(separator: ",")
                .map({ $0.trimmingCharacters(in: .whitespaces) })
                .contains("upgrade") == true,
              request.header("sec-websocket-version") == "13",
              let key = request.header("sec-websocket-key"),
              let decoded = Data(base64Encoded: key),
              decoded.count == 16 else {
            throw UpgradeError.badRequest
        }

        guard let hostHeader = request.header("host"),
              let requestAuthority = authority(from: "http://\(hostHeader)", scheme: "http", defaultPort: expectedPort),
              requestAuthority.port == expectedPort,
              allowedHosts.contains(requestAuthority.host) else {
            throw UpgradeError.forbidden
        }

        if let origin = request.header("origin") {
            guard let originAuthority = authority(from: origin, scheme: "http", defaultPort: expectedPort),
                  originAuthority.host == requestAuthority.host,
                  originAuthority.port == expectedPort else {
                throw UpgradeError.forbidden
            }

            let expectedOrigin = expectedPort == 80
                ? "http://\(originAuthority.host)"
                : "http://\(originAuthority.host):\(expectedPort)"
            guard origin == expectedOrigin,
                  hostHeader == expectedOrigin.dropFirst("http://".count).description else {
                throw UpgradeError.forbidden
            }
        }

        let digest = Insecure.SHA1.hash(data: Data((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").utf8))
        return Data(digest).base64EncodedString()
    }

    private static func authority(from value: String, scheme: String, defaultPort: UInt16) -> (host: String, port: UInt16)? {
        guard value.hasPrefix("\(scheme)://") else { return nil }
        let authority = String(value.dropFirst(scheme.count + 3))
        guard !authority.isEmpty, !authority.contains("/") else { return nil }

        if authority.hasPrefix("[") {
            guard let close = authority.firstIndex(of: "]") else { return nil }
            let host = String(authority[authority.index(after: authority.startIndex)..<close]).lowercased()
            let rest = String(authority[authority.index(after: close)...])
            if rest.isEmpty { return (host, defaultPort) }
            guard rest.first == ":", let port = UInt16(rest.dropFirst()) else { return nil }
            return (host, port)
        }

        let parts = authority.split(separator: ":", maxSplits: 1, omittingEmptySubsequences: false)
        guard !parts[0].isEmpty else { return nil }
        if parts.count == 1 { return (String(parts[0]).lowercased(), defaultPort) }
        guard let port = UInt16(parts[1]) else { return nil }
        return (String(parts[0]).lowercased(), port)
    }
}

public enum WebSocketEvent: Equatable, Sendable {
    case text(String)
    case ping(Data)
    case pong(Data)
    case close(Data)
    case protocolError(UInt16)
    case messageTooBig
    case invalidUTF8
}

public struct WebSocketFrameParser {
    private var buffer = Data()
    private var fragmented = Data()
    private var fragmentOpcode: UInt8?

    public init() {}

    public mutating func append(_ data: Data) -> [WebSocketEvent] {
        buffer.append(data)
        var events = [WebSocketEvent]()

        while true {
            guard buffer.count >= 2 else { break }
            let base = buffer.startIndex
            let b0 = buffer[base]
            let b1 = buffer[base + 1]
            let fin = b0 & 0x80 != 0
            let opcode = b0 & 0x0f
            let masked = b1 & 0x80 != 0

            if b0 & 0x70 != 0 {
                events.append(.protocolError(1002))
                buffer.removeAll()
                break
            }

            var length = Int(b1 & 0x7f)
            var header = 2
            if length == 126 {
                guard buffer.count >= 4 else { break }
                length = Int(UInt16(buffer[base + 2]) << 8 | UInt16(buffer[base + 3]))
                header = 4
            } else if length == 127 {
                guard buffer.count >= 10 else { break }
                var n: UInt64 = 0
                for i in 0..<8 { n = (n << 8) | UInt64(buffer[base + 2 + i]) }
                if n > UInt64(Int.max) {
                    events.append(.messageTooBig)
                    buffer.removeAll()
                    break
                }
                length = Int(n)
                header = 10
            }

            let control = opcode >= 8
            if control && (!fin || length > 125) {
                events.append(.protocolError(1002))
                buffer.removeAll()
                break
            }
            if !masked {
                events.append(.protocolError(1002))
                buffer.removeAll()
                break
            }
            if opcode == 0x8 && length == 1 {
                events.append(.protocolError(1002))
                buffer.removeAll()
                break
            }
            if length > 16_384 && !control {
                events.append(.messageTooBig)
                buffer.removeAll()
                break
            }

            let maskStart = header
            let payloadStart = header + 4
            guard buffer.count >= payloadStart + length else { break }
            let mask = Array(buffer[(base + maskStart)..<(base + payloadStart)])
            var payload = Data(buffer[(base + payloadStart)..<(base + payloadStart + length)])
            for i in 0..<payload.count { payload[payload.startIndex + i] ^= mask[i % 4] }
            buffer.removeFirst(payloadStart + length)

            switch opcode {
            case 0x0:
                guard let op = fragmentOpcode else {
                    events.append(.protocolError(1002))
                    continue
                }
                fragmented.append(payload)
                guard fragmented.count <= 16_384 else {
                    events.append(.messageTooBig)
                    fragmentOpcode = nil
                    fragmented.removeAll()
                    continue
                }
                if fin {
                    if op == 1 {
                        guard let text = String(data: fragmented, encoding: .utf8) else {
                            events.append(.invalidUTF8)
                            fragmentOpcode = nil
                            fragmented.removeAll()
                            continue
                        }
                        events.append(.text(text))
                    }
                    fragmentOpcode = nil
                    fragmented.removeAll()
                }
            case 0x1:
                if fragmentOpcode != nil {
                    events.append(.protocolError(1002))
                } else if fin {
                    guard let text = String(data: payload, encoding: .utf8) else {
                        events.append(.invalidUTF8)
                        continue
                    }
                    events.append(.text(text))
                } else {
                    fragmentOpcode = 1
                    fragmented = payload
                }
            case 0x2:
                events.append(.protocolError(1003))
            case 0x8:
                events.append(.close(payload))
            case 0x9:
                events.append(.ping(payload))
            case 0xA:
                events.append(.pong(payload))
            default:
                events.append(.protocolError(1002))
            }
        }
        return events
    }
}

public enum WebSocketEncoder {
    public static func text(_ string: String) -> Data { frame(opcode: 1, payload: Data(string.utf8)) }
    public static func pong(_ payload: Data = Data()) -> Data { frame(opcode: 10, payload: payload) }
    public static func close(code: UInt16 = 1000, reason: String = "") -> Data {
        frame(opcode: 8, payload: Data([UInt8(code >> 8), UInt8(code & 255)] + Array(reason.utf8)))
    }

    private static func frame(opcode: UInt8, payload: Data) -> Data {
        var out = Data([0x80 | opcode])
        if payload.count < 126 {
            out.append(UInt8(payload.count))
        } else if payload.count <= 65_535 {
            out.append(126)
            out.append(UInt8((payload.count >> 8) & 0xff))
            out.append(UInt8(payload.count & 0xff))
        } else {
            out.append(127)
            let n = UInt64(payload.count)
            for shift in stride(from: 56, through: 0, by: -8) { out.append(UInt8((n >> UInt64(shift)) & 255)) }
        }
        out.append(payload)
        return out
    }
}
