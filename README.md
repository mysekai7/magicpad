# MagicPad

Turn a jailbroken **Kindle Oasis 2 (9th Gen)** into a low-latency macOS Magic Trackpad and an e-ink desk clock with live Mac/T3 telemetry. MagicPad uses only Swift and Go standard/platform APIs.

![MagicPad Kindle Oasis 2 300 PPI E-Ink Desk Clock & Telemetry Dashboard](docs/kindle-dashboard.png)

## Highlights

- Native macOS server using `Network`, `ApplicationServices`, `CoreGraphics`, and `AppKit`.
- Kindle ARMv7 client using evdev multitouch, RFC 6455 WebSocket, and fbink rendering.
- USBNetwork-first connectivity with optional Wi-Fi failover configured by the Kindle deployment script.
- Kindle power management uses four states: active, wireless idle, disconnected standby, and low-battery sleep. Wireless idle reduces frontlight and telemetry wakeups; low-battery sleep lets Kindle screensaver safely take over and resumes with a clean redraw when power returns.
- Pointer acceleration, multi-display clamping, continuous inertial scrolling, keyboard shortcuts, physical-button drag, and telemetry.
- Smart **2-finger slide**: moves windows when over a titlebar/header, resizes/drags when over a window edge/corner or macOS resize/splitter/grab cursor (`↔`, `↕`, `⤢`, `✋`), performs normal inertial scrolling elsewhere, and starts I-beam text selection after a 200ms two-finger hold followed by movement.
- 3-finger tap remains middle click. Multi-finger grab/spread remain Apps/Show Desktop gestures.

## Architecture

```text
┌──────────────────────────────┐       WebSocket (v1 JSON)       ┌──────────────────────────────┐
│ Kindle Oasis 2 (Go / ARMv7)  │ ───────────────────────────────▶ │ MagicPad macOS Server        │
│ evdev touch + physical keys  │      USBNetwork / optional LAN │ CoreGraphics + Accessibility │
│ e-ink clock + telemetry      │                                  │ CGEvent injection + T3 data │
└──────────────────────────────┘                                  └──────────────────────────────┘
```

## Quick Start

> **Installing with an AI Agent?** Point Claude Code, Codex, Cursor, or Antigravity to [`AGENTS.md`](AGENTS.md) and ask: *"Read `AGENTS.md` and install MagicPad for my Mac and Kindle."* It includes preflight checks, exact human-in-the-loop checkpoints (like macOS Accessibility), and hardware troubleshooting.

### 1. Build and install the macOS server

Requirements: macOS 13+ and Swift 6+.

```bash
swift run MagicPad
```

Or install the background app:

```bash
chmod +x scripts/install-macos-app.sh
./scripts/install-macos-app.sh
```

Grant Accessibility permission to MagicPad in **System Settings → Privacy & Security → Accessibility**. After every rebuild of the ad-hoc-signed app, remove the old MagicPad entry and add the rebuilt app again.

The server exposes only the authenticated `/ws` WebSocket endpoint. Other HTTP paths return `404 Not Found`.

### 2. Deploy the Kindle client

The Kindle must already have jailbreak, KUAL, and USBNetwork installed. Build and deploy without installing anything on the Mac beyond the local build:

```bash
chmod +x scripts/deploy-kindle.sh
./scripts/deploy-kindle.sh --autostart
```

Use `ROTATE`, `WIFI_IP`, `MAC_IP`, `PORT`, and `TOKEN_FILE` environment variables when the local setup requires different values. Do not print or commit the token.

## Gesture Reference

| Input | Action |
| :--- | :--- |
| **1-finger move / tap** | Move cursor / left click, including native double/triple click tracking |
| **Double-tap + slide** | Optional legacy drag-lock selection gesture. Enable it with `DRAG_LOCK=1` or `--drag-lock` |
| **2-finger slide** | Smart routing: over a resize/splitter/grab cursor or window edge/corner → resize/drag directly; over a window titlebar/header → move window; elsewhere → inertial scrolling with axis lock |
| **2-finger hold (≥200ms) + drag** | Over an I-beam / selectable text target → left-button text selection; elsewhere → falls back to normal scrolling/titlebar drag |
| **2-finger tap** | Right click |
| **3-finger tap** | Middle click |
| **Multi-finger grab** | Open macOS Apps / Launchpad |
| **Multi-finger spread** | Show Desktop |
| **Left physical button** | Left click / hold-to-drag |
| **Right physical button** | Right click or configured Mission Control action |
| **Frontlight pill** | Cycle frontlight mode |
| **Hold both physical buttons** | Exit cleanly and restore Kindle UI |

## CLI Options

The macOS server supports:

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--port <port>` | `8765` | Listening TCP port |
| `--host <addr>` | `0.0.0.0` | Bind address |
| `--rotate-token` | `false` | Regenerate the persisted authentication token |
| `--no-menubar` | `false` | Run headless |
| `--no-telemetry` | `false` | Disable Mac and optional T3 telemetry |
| `--help`, `-h` | — | Print usage |

The Kindle client retains the `--three` flag and `SetThreeMode` API as harmless compatibility no-ops for existing scripts; 3-finger swipe/drag is removed.

## Security and Safety

- The WebSocket uses first-frame token authentication and strict local-origin checks.
- The token is stored under `~/.config/magicpad/token` with restrictive permissions. Never echo it, paste it into documentation, or commit it.
- Keep the plaintext WebSocket on a trusted USB or private network link; do not expose the port publicly.
- Never modify macOS TCC databases programmatically. Ask the user to grant Accessibility permission in System Settings.

## Health Diagnostics

Use the read-only doctor to inspect live Mac and Kindle health or analyze an archived lifecycle log:

```bash
./scripts/magicpad-doctor.py
./scripts/magicpad-doctor.py --log-file /tmp/magicpad.log
./scripts/magicpad-doctor.py --json --quiet-ok
```

`--json` is suitable for scheduled monitoring, while `--quiet-ok` keeps healthy scheduled runs silent.

## Development and Testing

```bash
swift test
swift build -c release
(cd kindle-client && go test -race -count=1 ./...)
(cd kindle-client && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/magicpad-kindle .)
git diff --check
```

Do not commit `.build/`, `kindle-client/build/`, tokens, or machine-specific network addresses.

## License

[MIT](LICENSE)
