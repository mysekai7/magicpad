import Foundation
import Darwin
import Security

public struct MagicPadConfig: Sendable, Equatable {
    public var port: UInt16 = 8765
    public var host = "0.0.0.0"
    public var rotateToken = false
    public var noMenuBar = false
    public var noTelemetry = false
    public var help = false
    
    public init(arguments: [String] = Array(CommandLine.arguments.dropFirst())) throws {
        var i = 0
        while i < arguments.count {
            switch arguments[i] {
            case "--port":
                guard i + 1 < arguments.count, let p = UInt16(arguments[i + 1]) else { throw ConfigError.invalidPort }
                port = p; i += 2
            case "--host":
                guard i + 1 < arguments.count else { throw ConfigError.missingValue("--host") }
                host = arguments[i + 1]; i += 2
            case "--rotate-token": rotateToken = true; i += 1
            case "--no-menubar": noMenuBar = true; i += 1
            case "--no-telemetry": noTelemetry = true; i += 1
            case "--help", "-h": help = true; i += 1
            default: throw ConfigError.unknownOption(arguments[i])
            }
        }
    }
}

public enum ConfigError: Error, Equatable, CustomStringConvertible {
    case invalidPort, missingValue(String), unknownOption(String)
    public var description: String {
        switch self { case .invalidPort: return "invalid port"; case .missingValue(let x): return "missing value for \(x)"; case .unknownOption(let x): return "unknown option \(x)" }
    }
}

public enum TokenStore {
    public static var tokenURL: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".config/magicpad/token")
    }
    
    public static func loadOrCreate(rotate: Bool = false) throws -> String {
        let dir = tokenURL.deletingLastPathComponent()
        try ensureDirectory(dir)
        try rejectSymlink(tokenURL)
        if !rotate {
            if let existing = try readExistingToken(at: tokenURL) { return existing }
        }
        var bytes = [UInt8](repeating: 0, count: 16)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess else { throw TokenError.randomFailure }
        let token = bytes.map { String(format: "%02x", $0) }.joined()
        let temp = dir.appendingPathComponent(".token.\(UUID().uuidString)")
        let fd = open(temp.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw TokenError.io }
        defer { close(fd); try? FileManager.default.removeItem(at: temp) }
        let data = Data(token.utf8)
        let written = data.withUnsafeBytes { write(fd, $0.baseAddress, data.count) }
        guard written == data.count else { throw TokenError.io }
        guard fchmod(fd, 0o600) == 0 else { throw TokenError.io }
        if !rotate {
            if link(temp.path, tokenURL.path) == 0 { return token }
            if errno == EEXIST, let existing = try readExistingToken(at: tokenURL) { return existing }
            throw TokenError.io
        }
        guard rename(temp.path, tokenURL.path) == 0 else { throw TokenError.io }
        return token
    }

    private static func readExistingToken(at url: URL) throws -> String? {
        let fd = open(url.path, O_RDONLY | O_NOFOLLOW)
        if fd >= 0 {
            defer { close(fd) }
            var data = Data()
            var chunk = [UInt8](repeating: 0, count: 4096)
            while true {
                let count = read(fd, &chunk, chunk.count)
                if count < 0 { throw TokenError.io }
                if count == 0 { break }
                data.append(contentsOf: chunk.prefix(count))
            }
            guard let raw = String(data: data, encoding: .utf8) else { throw TokenError.invalid }
            let token = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            guard token.utf8.count == 32, token.allSatisfy({ ($0 >= "0" && $0 <= "9") || ($0 >= "a" && $0 <= "f") }) else { throw TokenError.invalid }
            return token
        }
        if errno == ELOOP { throw TokenError.symlink }
        if errno != ENOENT { throw TokenError.io }
        return nil
    }
    
    public static func constantTimeEquals(_ lhs: String, _ rhs: String) -> Bool {
        let a = Array(lhs.utf8), b = Array(rhs.utf8)
        var result = UInt8(a.count == b.count ? 0 : 1)
        let n = max(a.count, b.count)
        for i in 0..<n { result |= (i < a.count ? a[i] : 0) ^ (i < b.count ? b[i] : 0) }
        return result == 0
    }
    
    private static func ensureDirectory(_ url: URL) throws {
        var st = stat()
        if lstat(url.path, &st) == 0 {
            guard (st.st_mode & S_IFMT) == S_IFDIR else { throw TokenError.invalid }
            _ = chmod(url.path, 0o700)
            return
        }
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
    }
    private static func rejectSymlink(_ url: URL) throws {
        var st = stat()
        if lstat(url.path, &st) == 0, (st.st_mode & S_IFMT) == S_IFLNK { throw TokenError.symlink }
    }
}

public enum TokenError: Error { case invalid, randomFailure, io, symlink }

public struct NetworkInterfaceInfo: Sendable, Equatable {
    public let name: String
    public let address: String
    public init(name: String, address: String) { self.name = name; self.address = address }
}

public enum NetworkInterfaces {
    public static func discover(activeOnly: Bool = false) -> [NetworkInterfaceInfo] {
        var result = [NetworkInterfaceInfo(name: "lo0", address: "127.0.0.1")]
        var ptr: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ptr) == 0, let first = ptr else { return result }
        defer { freeifaddrs(first) }
        var current: UnsafeMutablePointer<ifaddrs>? = first
        var found = Set<String>()
        while let item = current {
            let ifa = item.pointee
            current = ifa.ifa_next
            guard let addr = ifa.ifa_addr, addr.pointee.sa_family == UInt8(AF_INET), let name = ifa.ifa_name else { continue }
            if activeOnly && (ifa.ifa_flags & UInt32(IFF_UP)) == 0 { continue }
            let interface = String(cString: name)
            var host = [CChar](repeating: 0, count: Int(NI_MAXHOST))
            var storage = sockaddr_storage(); memcpy(&storage, addr, MemoryLayout<sockaddr_in>.size)
            let length = socklen_t(addr.pointee.sa_len)
            guard getnameinfo(withUnsafePointer(to: &storage) { UnsafeRawPointer($0).assumingMemoryBound(to: sockaddr.self) }, length, &host, socklen_t(host.count), nil, 0, NI_NUMERICHOST) == 0 else { continue }
            let ip = String(decoding: host.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }, as: UTF8.self)
            guard ip != "127.0.0.1", !found.contains(ip) else { continue }
            found.insert(ip); result.append(NetworkInterfaceInfo(name: interface, address: ip))
        }
        return result.sorted { rank($0.name) < rank($1.name) }
    }
    private static func rank(_ name: String) -> Int { name == "en0" ? 0 : (name.hasPrefix("en") ? 1 : (name.hasPrefix("bridge") ? 2 : 3)) }
}
