import AppKit
import Foundation
import MagicPadCore

func usage() {
    print("MagicPad — Kindle macOS trackpad server\nUsage: MagicPad [--port 8765] [--host 0.0.0.0] [--rotate-token] [--no-menubar] [--no-telemetry]")
}

let config: MagicPadConfig
do {
    config = try MagicPadConfig()
} catch {
    print("Invalid arguments: \(error)")
    usage()
    exit(2)
}
if config.help {
    usage()
    exit(0)
}

do {
    let token = try TokenStore.loadOrCreate(rotate: config.rotateToken)
    let engine = CGInputEngine()
    engine.releaseAll()
    let granted = engine.isAccessibilityGranted(prompt: !config.noMenuBar)
    if !granted {
        print("Accessibility permission is required: System Settings -> Privacy & Security -> Accessibility")
    }

    print("MagicPad started — waiting for Kindle WebSocket on port \(config.port).")
    print("Smart 2-finger titlebar drag is enabled; telemetry dashboard is Kindle-only.")
    fflush(stdout)

    if config.noMenuBar {
        let server = try MagicPadServer(config: config, token: token, inputEngine: engine)
        server.start()
        let group = DispatchGroup()
        group.enter()
        let signalQueue = DispatchQueue(label: "magicpad.signals")
        var stopped = false
        let sources = [SIGINT, SIGTERM].map { signalNumber -> DispatchSourceSignal in
            signal(signalNumber, SIG_IGN)
            let source = DispatchSource.makeSignalSource(signal: signalNumber, queue: signalQueue)
            source.setEventHandler {
                guard !stopped else { return }
                stopped = true
                server.stop()
                group.leave()
            }
            source.resume()
            return source
        }
        _ = sources
        group.wait()
    } else {
        MainActor.assumeIsolated {
            let app = NSApplication.shared
            app.setActivationPolicy(.accessory)
            let menuBar = MenuBarController(
                port: config.port,
                initialSnapshot: SessionSnapshot(connected: false, accessibilityGranted: granted)
            )

            do {
                let server = try MagicPadServer(config: config, token: token, inputEngine: engine, onStateChange: { snapshot in
                    Task { @MainActor in
                        menuBar.update(snapshot)
                    }
                }, onTelemetry: { payload in
                    Task { @MainActor in
                        menuBar.updateTelemetry(payload)
                    }
                })
                let stopAndQuit = {
                    server.stop()
                    app.terminate(nil)
                }
                menuBar.setOnQuit(stopAndQuit)
                server.start()

                var stopped = false
                let sources = [SIGINT, SIGTERM].map { signalNumber -> DispatchSourceSignal in
                    signal(signalNumber, SIG_IGN)
                    let source = DispatchSource.makeSignalSource(signal: signalNumber, queue: .main)
                    source.setEventHandler {
                        guard !stopped else { return }
                        stopped = true
                        stopAndQuit()
                    }
                    source.resume()
                    return source
                }
                _ = sources
                app.run()
            } catch {
                print("Failed to start server: \(error)")
                exit(1)
            }
        }
    }
} catch {
    print("Startup error: \(error)")
    exit(1)
}
