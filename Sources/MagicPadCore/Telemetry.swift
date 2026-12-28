import Foundation
import Darwin

public struct T3ThreadEntry: Equatable, Sendable {
    public let threadId: String
    public let status: String
    public let waitingForInput: Bool
    public let settled: Bool
    public let title: String
    public init(threadId: String, status: String, waitingForInput: Bool, settled: Bool, title: String) {
        self.threadId = threadId; self.status = status; self.waitingForInput = waitingForInput; self.settled = settled; self.title = title
    }
}

public final class SystemMetricsCollector: @unchecked Sendable {
    private var previousCPU: host_cpu_load_info_data_t?
    private let lock = NSLock()

    public init() {}

    public func reset() {
        lock.lock(); defer { lock.unlock() }
        previousCPU = nil
    }

    public func sample() -> SystemMetrics {
        lock.lock(); defer { lock.unlock() }
        let cpu = cpuPercent()
        let memory = memoryMetrics()
        let swap = swapUsedGB()
        let disk = diskMetrics()
        return SystemMetrics(cpuPercent: cpu, memPercent: memory.percent, memUsedGB: memory.used, memTotalGB: memory.total, swapUsedGB: swap, diskPercent: disk.percent, diskFreeGB: disk.free)
    }

    private func cpuPercent() -> Int {
        var count = mach_msg_type_number_t(MemoryLayout<host_cpu_load_info_data_t>.size / MemoryLayout<integer_t>.size)
        var info = host_cpu_load_info_data_t()
        let result = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) { host_statistics(mach_host_self(), HOST_CPU_LOAD_INFO, $0, &count) }
        }
        guard result == KERN_SUCCESS else { return 0 }
        let current = info
        defer { previousCPU = current }
        guard let previous = previousCPU else { return 0 }
        return Self.cpuPercent(from: previous.cpu_ticks, to: current.cpu_ticks)
    }

    /// Computes busy CPU percentage from Mach `host_cpu_load_info.cpu_ticks` tuples:
    /// index 0 = CPU_STATE_USER, 1 = CPU_STATE_SYSTEM, 2 = CPU_STATE_IDLE, 3 = CPU_STATE_NICE.
    public static func cpuPercent(
        from previous: (UInt32, UInt32, UInt32, UInt32),
        to current: (UInt32, UInt32, UInt32, UInt32)
    ) -> Int {
        let user = UInt64(current.0 &- previous.0)
        let system = UInt64(current.1 &- previous.1)
        let idle = UInt64(current.2 &- previous.2)
        let nice = UInt64(current.3 &- previous.3)
        let total = user + system + idle + nice
        guard total > 0 else { return 0 }
        return max(0, min(100, Int((Double(user + system + nice) / Double(total) * 100).rounded())))
    }

    private func memoryMetrics() -> (percent: Int, used: Double, total: Double) {
        var count = mach_msg_type_number_t(MemoryLayout<vm_statistics64_data_t>.size / MemoryLayout<integer_t>.size)
        var stats = vm_statistics64_data_t()
        let result = withUnsafeMutablePointer(to: &stats) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) { host_statistics64(mach_host_self(), HOST_VM_INFO64, $0, &count) }
        }
        let totalBytes = Double(ProcessInfo.processInfo.physicalMemory)
        guard result == KERN_SUCCESS, totalBytes > 0 else { return (0, 0, roundGiB(totalBytes)) }
        let pageSize = UInt64(max(1, sysconf(Int32(_SC_PAGESIZE))))
        // Matches macOS Activity Monitor "Memory Used": App Memory (internal - purgeable) + Wired + Compressed.
        let appPages = UInt64(stats.internal_page_count) &- UInt64(min(stats.internal_page_count, stats.purgeable_count))
        let usedPages = appPages + UInt64(stats.wire_count) + UInt64(stats.compressor_page_count)
        let usedBytes = min(totalBytes, Double(usedPages) * Double(pageSize))
        return (max(0, min(100, Int((usedBytes / totalBytes * 100).rounded()))), roundGiB(usedBytes), roundGiB(totalBytes))
    }

    private func swapUsedGB() -> Double {
        var usage = xsw_usage()
        var size = MemoryLayout<xsw_usage>.size
        guard sysctlbyname("vm.swapusage", &usage, &size, nil, 0) == 0 else { return 0 }
        return roundGiB(Double(usage.xsu_used))
    }

    private func diskMetrics() -> (percent: Int, free: Double) {
        guard let values = try? URL(fileURLWithPath: "/").resourceValues(forKeys: [.volumeTotalCapacityKey, .volumeAvailableCapacityForImportantUsageKey]),
              let total = values.volumeTotalCapacity, let available = values.volumeAvailableCapacityForImportantUsage, total > 0 else { return (0, 0) }
        let used = max(0.0, Double(total) - Double(available))
        return (max(0, min(100, Int((used / Double(total) * 100).rounded()))), roundDecimalGB(Double(available)))
    }

    private func roundGiB(_ bytes: Double) -> Double { (bytes / 1_073_741_824.0 * 10).rounded() / 10 }
    private func roundDecimalGB(_ bytes: Double) -> Double { (bytes / 1_000_000_000.0 * 10).rounded() / 10 }
}

public enum T3CLIParser {
    public static func parseLimits(_ data: Data) -> [T3QuotaWindow] {
        guard let root = jsonObject(data), let accounts = root["accounts"] as? [[String: Any]] else { return [] }
        var result = [(window: T3QuotaWindow, active: Bool, order: Int)]()
        var order = 0
        for account in accounts {
            guard let windows = account["limits"] as? [String: Any], let entries = windows["windows"] as? [[String: Any]] else { continue }
            for entry in entries {
                let kind = entry["kind"] as? String ?? ""
                let label = entry["label"] as? String ?? kind
                let used = number(entry["usedPercent"])
                let remaining = clampPercent(number(entry["remainingPercent"]) ?? (100 - (used ?? 0)).rounded())
                result.append((T3QuotaWindow(label: compactQuotaLabel(kind: kind, label: label), remainingPercent: remaining), remaining < 100, order))
                order += 1
            }
        }
        return result.sorted { lhs, rhs in
            if lhs.active != rhs.active { return lhs.active && !rhs.active }
            if lhs.active && lhs.window.remainingPercent != rhs.window.remainingPercent { return lhs.window.remainingPercent < rhs.window.remainingPercent }
            return lhs.order < rhs.order
        }.prefix(3).map(\.window)
    }

    public static func parseTokens(_ data: Data) -> (todayCostUsd: Double, topModels: [T3ModelUsage]) {
        guard let root = jsonObject(data), let buckets = root["buckets"] as? [[String: Any]] else { return (0, []) }
        var aggregates = [String: (tokens: Int64, cost: Double)]()
        var totalCost = 0.0
        for bucket in buckets {
            let name = compactModelName(bucket["model"] as? String ?? "")
            guard !name.isEmpty else { continue }
            let totals = bucket["totals"] as? [String: Any] ?? [:]
            let tokens = ["uncachedInputTokens", "cachedInputTokens", "cacheCreationTokens", "outputTokens"].reduce(Int64(0)) { $0 + Int64(number(totals[$1]) ?? 0) }
            let cost = number(bucket["costUsd"]) ?? 0
            totalCost += cost
            let old = aggregates[name] ?? (0, 0)
            aggregates[name] = (old.tokens + tokens, old.cost + cost)
        }
        let models = aggregates.map { T3ModelUsage(name: $0.key, totalTokens: $0.value.tokens, costUsd: roundCents($0.value.cost)) }.sorted { $0.totalTokens != $1.totalTokens ? $0.totalTokens > $1.totalTokens : $0.name < $1.name }.prefix(3)
        return (roundCents(totalCost), Array(models))
    }

    public static func compactModelName(_ raw: String) -> String {
        let value = raw.split(separator: "/").last.map(String.init) ?? raw
        let known: [String: String] = ["gemini-4-neon": "NEON", "gemini-4-helium": "HELIUM", "gemini-4-carbon": "CARBON", "gemini-4-hydrogen": "HYDROGEN", "deepseek-flash": "DS-FLASH", "claude-opus-5-5": "OPUS-5.5", "claude-sonnet-5-5": "SONNET", "gpt-6.1-terra": "GPT-6.1", "gpt-6.2-sol": "GPT-6.2", "gpt-6.3-astra": "GPT-6.3"]
        if let result = known[value.lowercased()] { return result }
        return asciiUpper(value, maxLength: 9)
    }

    public static func parseThreads(_ data: Data) -> [T3ThreadEntry] {
        guard let root = jsonValue(data) else { return [] }
        let raw: [[String: Any]]
        if let array = root as? [[String: Any]] { raw = array }
        else if let object = root as? [String: Any], let array = object["threads"] as? [[String: Any]] { raw = array }
        else { return [] }
        var seen = Set<String>(); var result = [T3ThreadEntry]()
        for item in raw {
            guard let id = item["threadId"] as? String, !id.isEmpty, seen.insert(id).inserted else { continue }
            result.append(T3ThreadEntry(threadId: id, status: item["status"] as? String ?? "", waitingForInput: item["waitingForInput"] as? Bool ?? false, settled: item["settled"] as? Bool ?? false, title: item["title"] as? String ?? ""))
        }
        return result
    }

    public static func summarizeThreads(_ entries: [T3ThreadEntry]) -> (running: Int, waiting: Int, failed: Int, waitingTitle: String?) {
        var running = 0, waiting = 0, failed = 0; var title: String?
        var seen = Set<String>()
        for entry in entries where !entry.settled && seen.insert(entry.threadId).inserted {
            if entry.waitingForInput || entry.status == "waiting" { waiting += 1; if title == nil { let compact = compactTitle(entry.title); if !compact.isEmpty { title = compact } } }
            else if entry.status == "failed" { failed += 1 }
            else if ["running", "starting", "preparing", "queued"].contains(entry.status) { running += 1 }
        }
        return (running, waiting, failed, title)
    }

    private static func jsonObject(_ data: Data) -> [String: Any]? { (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] }
    private static func jsonValue(_ data: Data) -> Any? { try? JSONSerialization.jsonObject(with: data) }
    private static func number(_ value: Any?) -> Double? {
        guard let value else { return nil }
        if let number = value as? NSNumber {
            if CFGetTypeID(number) == CFBooleanGetTypeID() { return nil }
            return number.doubleValue
        }
        if let string = value as? String { return Double(string) }
        return nil
    }
    private static func clampPercent(_ value: Double) -> Int { max(0, min(100, Int(value.rounded()))) }
    private static func roundCents(_ value: Double) -> Double { (value * 100).rounded() / 100 }
    private static func asciiUpper(_ value: String, maxLength: Int) -> String { String(value.unicodeScalars.filter { $0.value >= 32 && $0.value < 127 }.map { Character(String($0)).uppercased() }.joined().prefix(maxLength)) }
    private static func compactQuotaLabel(kind: String, label: String) -> String {
        let lower = label.lowercased()
        if lower.contains("claude and gpt") && lower.contains("session") { return "CG-5H" }
        if lower.contains("claude and gpt") && lower.contains("weekly") { return "CG-WK" }
        if lower == "session" || kind.lowercased() == "session" { return "5H" }
        if lower == "weekly" || kind.lowercased() == "weekly" { return "WK" }
        return asciiUpper(label.isEmpty ? kind : label, maxLength: 8)
    }
    private static func compactTitle(_ title: String) -> String { asciiUpper(title, maxLength: 16) }
}

private final class DataBox: @unchecked Sendable {
    var data = Data()
}

public final class TelemetryPoller: @unchecked Sendable {
    public typealias CommandRunner = @Sendable (String, [String]) -> Data?

    private let queue = DispatchQueue(label: "magicpad.telemetry", qos: .utility)
    private let workQueue = DispatchQueue(label: "magicpad.telemetry.cli", qos: .utility)
    private let sampleSystem: @Sendable () -> SystemMetrics
    private let resetSystem: @Sendable () -> Void
    private let projectsProvider: @Sendable () -> [String]
    private let commandRunner: CommandRunner
    private let t3PathProvider: @Sendable () -> String?
    private var onTelemetry: @Sendable (TelemetryPayload) -> Void
    private var connected = false
    private var generation: UInt64 = 0
    private var lastSent: TelemetryPayload?
    private var systemTimer: DispatchSourceTimer?
    private var initialCPUTimer: DispatchSourceTimer?
    private var usageTimer: DispatchSourceTimer?
    private var threadTimer: DispatchSourceTimer?
    private var stopped = false
    private var t3Path: String?
    private var projects: [String] = []
    private var cachedLimits: [T3QuotaWindow] = []
    private var cachedTokens: (Double, [T3ModelUsage]) = (0, [])
    private var cachedThreads: (Int, Int, Int, String?) = (0, 0, 0, nil)
    private var limitsAvailable = false
    private var tokensAvailable = false
    private var threadsAvailable = false
    private var usageInFlight = false
    private var threadsInFlight = false

    public convenience init(onTelemetry: @escaping @Sendable (TelemetryPayload) -> Void) {
        let collector = SystemMetricsCollector()
        let projectsURL = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".config/magicpad/t3-projects")
        self.init(
            sampleSystem: { collector.sample() },
            resetSystem: { collector.reset() },
            projectsProvider: { Self.loadProjects(at: projectsURL) },
            t3PathProvider: { Self.findT3() },
            commandRunner: { path, args in Self.runProcess(path: path, arguments: args, timeout: 5.0) },
            onTelemetry: onTelemetry
        )
    }

    public init(
        sampleSystem: @escaping @Sendable () -> SystemMetrics,
        resetSystem: @escaping @Sendable () -> Void = {},
        projectsProvider: @escaping @Sendable () -> [String] = { [] },
        t3PathProvider: @escaping @Sendable () -> String? = { nil },
        commandRunner: @escaping CommandRunner = { _, _ in nil },
        onTelemetry: @escaping @Sendable (TelemetryPayload) -> Void
    ) {
        self.sampleSystem = sampleSystem
        self.resetSystem = resetSystem
        self.projectsProvider = projectsProvider
        self.t3PathProvider = t3PathProvider
        self.commandRunner = commandRunner
        self.onTelemetry = onTelemetry
    }

    public func setSink(_ sink: @escaping @Sendable (TelemetryPayload) -> Void) { queue.async { self.onTelemetry = sink } }

    public func resendCurrent() {
        queue.async {
            guard !self.stopped, self.connected else { return }
            if let last = self.lastSent {
                self.onTelemetry(last)
            } else {
                self.publishSystem()
            }
        }
    }

    public func setConnected(_ value: Bool) {
        queue.async {
            guard !self.stopped else { return }
            if value {
                guard !self.connected else { return }
                self.connected = true
                self.generation &+= 1
                self.lastSent = nil
                self.resetT3Cache()
                self.resetSystem()
                self.projects = self.projectsProvider()
                self.t3Path = self.t3PathProvider()
                self.publishSystem()
                self.refreshUsage(expectedGen: self.generation)
                if !self.projects.isEmpty { self.refreshThreads(expectedGen: self.generation) }
                self.startTimers(expectedGen: self.generation)
            } else {
                self.connected = false
                self.generation &+= 1
                self.cancelTimers()
                self.lastSent = nil
                self.resetT3Cache()
            }
        }
    }

    public func stop() {
        queue.sync {
            stopped = true
            connected = false
            generation &+= 1
            cancelTimers()
            lastSent = nil
        }
    }

    private func resetT3Cache() {
        cachedLimits = []
        cachedTokens = (0, [])
        cachedThreads = (0, 0, 0, nil)
        limitsAvailable = false
        tokensAvailable = false
        threadsAvailable = false
        usageInFlight = false
        threadsInFlight = false
    }

    private func cancelTimers() {
        systemTimer?.cancel(); systemTimer = nil
        initialCPUTimer?.cancel(); initialCPUTimer = nil
        usageTimer?.cancel(); usageTimer = nil
        threadTimer?.cancel(); threadTimer = nil
    }

    private func startTimers(expectedGen: UInt64) {
        cancelTimers()
        // Quick 1s follow-up sample so CPU% moves off initial baseline immediately.
        let quick = DispatchSource.makeTimerSource(queue: queue)
        quick.schedule(deadline: .now() + .seconds(1))
        quick.setEventHandler { [weak self] in
            guard let self, self.connected, self.generation == expectedGen else { return }
            self.initialCPUTimer?.cancel()
            self.initialCPUTimer = nil
            self.publishSystem()
        }
        initialCPUTimer = quick
        quick.resume()

        systemTimer = timer(interval: 10) { [weak self] in
            guard let self, self.connected, self.generation == expectedGen else { return }
            self.publishSystem()
        }
        usageTimer = timer(interval: 60) { [weak self] in
            guard let self, self.connected, self.generation == expectedGen else { return }
            self.refreshUsage(expectedGen: expectedGen)
        }
        if !projects.isEmpty {
            threadTimer = timer(interval: 15) { [weak self] in
                guard let self, self.connected, self.generation == expectedGen else { return }
                self.refreshThreads(expectedGen: expectedGen)
            }
        }
    }

    private func timer(interval: Int, action: @escaping () -> Void) -> DispatchSourceTimer {
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + .seconds(interval), repeating: .seconds(interval))
        timer.setEventHandler(handler: action)
        timer.resume()
        return timer
    }

    private func publishSystem() {
        guard connected else { return }
        publish(TelemetryPayload(system: sampleSystem(), t3: makeT3()))
    }

    private func publish(_ payload: TelemetryPayload) {
        guard connected, payload != lastSent else { return }
        lastSent = payload
        onTelemetry(payload)
    }

    private func makeT3() -> T3Metrics? {
        guard limitsAvailable || tokensAvailable || threadsAvailable else { return nil }
        return T3Metrics(
            available: true,
            runningThreads: threadsAvailable ? cachedThreads.0 : 0,
            waitingThreads: threadsAvailable ? cachedThreads.1 : 0,
            failedThreads: threadsAvailable ? cachedThreads.2 : 0,
            waitingTitle: threadsAvailable ? cachedThreads.3 : nil,
            quotas: limitsAvailable ? cachedLimits : [],
            todayCostUsd: tokensAvailable ? cachedTokens.0 : 0,
            topModels: tokensAvailable ? cachedTokens.1 : []
        )
    }

    private func refreshUsage(expectedGen: UInt64) {
        guard connected, generation == expectedGen, !usageInFlight, let path = t3Path else { return }
        usageInFlight = true
        let runner = commandRunner
        workQueue.async { [weak self] in
            let limitsData = runner(path, ["usage", "limits"])
            let tokensData = runner(path, ["usage", "tokens"])
            let parsedLimits = limitsData.map { T3CLIParser.parseLimits($0) }
            let parsedTokens = tokensData.map { T3CLIParser.parseTokens($0) }
            guard let strongSelf = self else { return }
            strongSelf.queue.async {
                guard strongSelf.connected, strongSelf.generation == expectedGen else { return }
                strongSelf.usageInFlight = false
                if let parsedLimits {
                    strongSelf.cachedLimits = parsedLimits
                    strongSelf.limitsAvailable = true
                } else {
                    strongSelf.cachedLimits = []
                    strongSelf.limitsAvailable = false
                }
                if let parsedTokens {
                    strongSelf.cachedTokens = parsedTokens
                    strongSelf.tokensAvailable = true
                } else {
                    strongSelf.cachedTokens = (0, [])
                    strongSelf.tokensAvailable = false
                }
                strongSelf.publishSystem()
            }
        }
    }

    private func refreshThreads(expectedGen: UInt64) {
        guard connected, generation == expectedGen, !threadsInFlight, let path = t3Path, !projects.isEmpty else { return }
        threadsInFlight = true
        let projectList = projects
        let runner = commandRunner
        workQueue.async { [weak self] in
            var entries = [T3ThreadEntry]()
            var anySuccess = false
            for project in projectList {
                if let data = runner(path, ["thread", "list", "--project", project, "--json"]) {
                    anySuccess = true
                    entries.append(contentsOf: T3CLIParser.parseThreads(data))
                }
            }
            let summary = anySuccess ? T3CLIParser.summarizeThreads(entries) : nil
            guard let strongSelf = self else { return }
            strongSelf.queue.async {
                guard strongSelf.connected, strongSelf.generation == expectedGen else { return }
                strongSelf.threadsInFlight = false
                if let summary {
                    strongSelf.cachedThreads = (summary.running, summary.waiting, summary.failed, summary.waitingTitle)
                    strongSelf.threadsAvailable = true
                } else {
                    strongSelf.cachedThreads = (0, 0, 0, nil)
                    strongSelf.threadsAvailable = false
                }
                strongSelf.publishSystem()
            }
        }
    }

    private static func runProcess(path: String, arguments: [String], timeout: TimeInterval) -> Data? {
        let task = Process()
        task.executableURL = URL(fileURLWithPath: path)
        task.arguments = arguments
        let outputPipe = Pipe()
        task.standardOutput = outputPipe
        task.standardError = FileHandle.nullDevice

        let done = DispatchSemaphore(value: 0)
        task.terminationHandler = { _ in done.signal() }

        do {
            try task.run()
        } catch {
            try? outputPipe.fileHandleForReading.close()
            try? outputPipe.fileHandleForWriting.close()
            return nil
        }
        // Close parent's write end immediately so EOF triggers cleanly when child exits.
        try? outputPipe.fileHandleForWriting.close()

        // Drain stdout concurrently while the child runs to prevent 64 KiB pipe buffer deadlocks.
        let readGroup = DispatchGroup()
        let box = DataBox()
        let readHandle = outputPipe.fileHandleForReading
        readGroup.enter()
        DispatchQueue.global(qos: .utility).async {
            box.data = readHandle.readDataToEndOfFile()
            try? readHandle.close()
            readGroup.leave()
        }

        if done.wait(timeout: .now() + timeout) == .timedOut {
            task.terminate()
            _ = done.wait(timeout: .now() + .milliseconds(500))
            _ = readGroup.wait(timeout: .now() + .milliseconds(500))
            return nil
        }
        _ = readGroup.wait(timeout: .now() + .seconds(1))
        guard task.terminationStatus == 0 else { return nil }
        return box.data
    }

    private static func loadProjects(at url: URL) -> [String] {
        guard FileManager.default.fileExists(atPath: url.path), let text = try? String(contentsOf: url, encoding: .utf8) else { return [] }
        return text.split(whereSeparator: \.isNewline).map(String.init).map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty && !$0.hasPrefix("#") }
    }

    private static func findT3() -> String? {
        let candidates = [NSHomeDirectory() + "/.local/bin/t3", "/opt/homebrew/bin/t3", "/usr/local/bin/t3"]
            + (ProcessInfo.processInfo.environment["PATH"] ?? "").split(separator: ":").map { String($0) + "/t3" }
        return candidates.first { FileManager.default.isExecutableFile(atPath: $0) }
    }
}
