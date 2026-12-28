import AppKit
import Foundation
import MagicPadCore

@MainActor
final class MenuBarController: NSObject, NSMenuDelegate {
    private let statusItem: NSStatusItem
    private let menu = NSMenu()
    private let port: UInt16
    private let token: String
    private var onQuit: () -> Void
    private var snapshot: SessionSnapshot
    private var telemetry: TelemetryPayload?

    private let connectionItem = NSMenuItem(title: "", action: nil, keyEquivalent: "")
    private let accessibilityItem = NSMenuItem(title: "", action: #selector(openAccessibilitySettings), keyEquivalent: "")
    private let kindleItem = NSMenuItem(title: "", action: nil, keyEquivalent: "")
    private let systemItem = NSMenuItem(title: "", action: nil, keyEquivalent: "")
    private let t3Item = NSMenuItem(title: "", action: nil, keyEquivalent: "")
    private let copyURLItem = NSMenuItem(title: "Copy Phone Pairing URL", action: #selector(copyPairingURL), keyEquivalent: "c")

    init(port: UInt16, token: String, initialSnapshot: SessionSnapshot, onQuit: @escaping () -> Void = {}) {
        self.port = port
        self.token = token
        self.snapshot = initialSnapshot
        self.onQuit = onQuit
        self.statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        super.init()

        menu.delegate = self
        menu.autoenablesItems = false
        connectionItem.isEnabled = false
        kindleItem.isEnabled = false
        systemItem.isEnabled = false
        t3Item.isEnabled = false
        accessibilityItem.target = self
        copyURLItem.target = self

        let quitItem = NSMenuItem(title: "Quit MagicPad", action: #selector(quitApp), keyEquivalent: "q")
        quitItem.target = self

        menu.addItem(connectionItem)
        menu.addItem(accessibilityItem)
        menu.addItem(.separator())
        menu.addItem(kindleItem)
        menu.addItem(systemItem)
        menu.addItem(t3Item)
        menu.addItem(copyURLItem)
        menu.addItem(.separator())
        menu.addItem(quitItem)

        statusItem.menu = menu
        render()
    }

    func setOnQuit(_ handler: @escaping () -> Void) {
        onQuit = handler
    }

    func update(_ newSnapshot: SessionSnapshot) {
        snapshot = newSnapshot
        render()
    }

    func updateTelemetry(_ payload: TelemetryPayload) {
        telemetry = payload
        render()
    }

    func menuWillOpen(_ menu: NSMenu) {
        render()
    }

    private func render() {
        if let button = statusItem.button {
            let symbolName: String
            if !snapshot.accessibilityGranted {
                symbolName = "exclamationmark.triangle"
            } else if snapshot.connected {
                symbolName = "rectangle.and.hand.point.up.left.fill"
            } else {
                symbolName = "rectangle.and.hand.point.up.left"
            }
            if let img = NSImage(systemSymbolName: symbolName, accessibilityDescription: "MagicPad") {
                img.isTemplate = true
                button.image = img
                button.title = ""
            } else {
                button.title = snapshot.connected ? "MP ●" : "MP"
            }
            button.appearsDisabled = snapshot.accessibilityGranted && !snapshot.connected
            button.toolTip = snapshot.connected
                ? "MagicPad — Device Connected"
                : (snapshot.accessibilityGranted ? "MagicPad — Waiting for device" : "MagicPad — Accessibility permission required")
        }

        connectionItem.title = snapshot.connected ? "● Status: Connected" : "○ Status: Waiting for device…"
        if snapshot.accessibilityGranted {
            accessibilityItem.title = "✓ Accessibility: Granted"
            accessibilityItem.isEnabled = false
        } else {
            accessibilityItem.title = "⚠ Grant Accessibility Permission…"
            accessibilityItem.isEnabled = true
        }

        let interfaces = NetworkInterfaces.discover()
        if let usb = interfaces.first(where: { $0.address == "192.168.15.201" }) {
            kindleItem.title = "Kindle USB: \(usb.address):\(port) (Ready)"
        } else {
            kindleItem.title = "Kindle USB: Not detected"
        }
        if let telemetry {
            let system = telemetry.system
            let swapPart = system.swapUsedGB >= 1.0 ? String(format: " · SWP %.1fG", system.swapUsedGB) : ""
            systemItem.title = String(format: "System: CPU %d%% · MEM %d%% (%.1f/%.1fG)%@ · DISK %d%% (%.1fG free)", system.cpuPercent, system.memPercent, system.memUsedGB, system.memTotalGB, swapPart, system.diskPercent, system.diskFreeGB)
            systemItem.isHidden = false
            if let t3 = telemetry.t3, t3.available {
                var parts = [String]()
                if t3.runningThreads > 0 { parts.append("\(t3.runningThreads) run") }
                if t3.waitingThreads > 0 { parts.append("\(t3.waitingThreads) wait") }
                if t3.failedThreads > 0 { parts.append("\(t3.failedThreads) fail") }
                for q in t3.quotas { parts.append("\(q.label) \(q.remainingPercent)%") }
                if !t3.topModels.isEmpty { parts.append(String(format: "Today $%.2f", t3.todayCostUsd)) }
                if !parts.isEmpty {
                    t3Item.title = "T3: " + parts.joined(separator: " · ")
                    t3Item.isHidden = false
                } else {
                    t3Item.isHidden = true
                }
            } else {
                t3Item.isHidden = true
            }
        } else {
            systemItem.isHidden = true
            t3Item.isHidden = true
        }
        copyURLItem.isEnabled = true
    }

    @objc private func openAccessibilitySettings() {
        if let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility") {
            NSWorkspace.shared.open(url)
        }
    }

    @objc private func copyPairingURL() {
        let interfaces = NetworkInterfaces.discover()
        let primary = interfaces.first(where: { $0.name == "en0" })
            ?? interfaces.first(where: { $0.name != "lo0" })
            ?? interfaces[0]
        let url = "http://\(primary.address):\(port)/#token=\(token)"
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(url, forType: .string)
    }

    @objc private func quitApp() {
        onQuit()
    }
}
