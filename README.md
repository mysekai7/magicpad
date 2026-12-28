# MagicPad

Turn an idle **Kindle (e.g. Kindle Oasis 2)**, **iPhone**, or **Android phone** into a low-latency macOS **Magic Trackpad** — with **zero third-party dependencies** across Swift, Go, and Web.

On Kindle Oasis 2, MagicPad also transforms the matte 300 PPI e-ink screen into a **minimalist desk clock + live Mac & T3 Code telemetry dashboard + hardware-button trackpad** with zero burn-in and ~1.5 ms USB wired latency.

![MagicPad Kindle Oasis 2 300 PPI E-Ink Desk Clock & Telemetry Dashboard](docs/kindle-dashboard.png)

---

## Highlights

- **Zero external dependencies**:
  - **macOS Server (`Sources/`)**: Pure Swift using Apple frameworks only (`Network`, `CryptoKit`, `CoreGraphics`, `CoreImage`, `AppKit`, `ApplicationServices`).
  - **Kindle Client (`kindle-client/`)**: Pure Go standard library (`evdev` Linux multitouch Protocol B, RFC 6455 WebSocket client, 300 PPI grayscale PNG UI renderer via `fbink`).
  - **Phone Web/PWA Client (`Sources/MagicPadCore/Resources/Web/`)**: Vanilla HTML/CSS/JS with pure-black OLED mode and no build step.
- **macOS-native trackpad feel**:
  - Non-linear pointer acceleration with EMA velocity smoothing and sub-pixel remainder accumulation.
  - Multi-display clamping projected onto the exact union of active `CGDisplayBounds` rectangles (no cursor traps in L-shaped display gaps).
  - Continuous pixel scrolling (`scrollPhase` including `MayBegin`, `Began`, `Changed`, `Ended`) with 60 Hz inertial momentum decay and instant stop on touch-down.
  - Browser two-finger swipe-back / swipe-forward support with horizontal scroll boost and gentle axis locking.
  - Consecutive single / double / triple-click state tracking and private `CGEventSource` modifier isolation (no stuck modifier keys).
- **Kindle Oasis 2 appliance mode**:
  - Uses the 7" matte capacitive screen (`cyttsp5_mt`) + both physical page-turn buttons (`gpio-keys`) for physical Left Click / Hold-to-Drag and Right Click.
  - Orientation-aware 300 PPI e-ink desk clock (updates flashlessly every minute) with live Mac resource telemetry (CPU, Activity Monitor–aligned Memory/Swap, Finder-aligned Disk with high-usage alert pills), optional official `t3` CLI quota/model usage & thread radar, and pixel-aligned bottom shortcut bar (`MISSION` / `< SPACE` / `SPACE >` / `APPS`).
  - Pauses Kindle's native status bar (`pillow` / `awesome`) and auto-sleep while active, restoring both cleanly on exit.
  - Connects over wired USBNetwork (`192.168.15.244` → `192.168.15.201:8765`) for ~1.5 ms latency and continuous charging.
- **Native macOS menu bar status app**:
  - Clean `NSStatusItem` icon in the top menu bar (no Dock clutter) showing live connection state (`Connected` / `Waiting`), Accessibility permission status with 1-click System Settings shortcut, Kindle USB interface status, and 1-click `Copy Phone Pairing URL`.
- **Dual-mode USB + Wi-Fi auto-failover**:
  - Kindle prioritizes the dedicated ~1.5 ms USB link (`192.168.15.201:8765`), automatically fails over to Wi-Fi when unplugged so you can use it wirelessly, and seamlessly reclaims USB as soon as you plug the cable back in (status badge shows `USB CONNECTED` vs `WIFI CONNECTED`).
  - Phone Wi-Fi clients also support macOS `.local` mDNS hostnames so bookmarks survive router DHCP changes.
- **Safety & session hygiene**:
  - Single-controller lease arbitration with automatic `releaseAll()` fail-safe on disconnect, takeover, dead-peer timeout, Accessibility revocation, or `SIGINT`/`SIGTERM`.
  - 128-bit persisted auth token (`~/.config/magicpad/token`, `0700`/`0600`), `#token` fragment delivery + first-frame WebSocket auth, and strict `Origin` allowlist checks.

---

## Architecture

```text
┌──────────────────────────────┐        WebSocket (v1 JSON, TCP_NODELAY)        ┌─────────────────────────────────┐
│  Kindle Oasis 2 (Go / ARMv7) │ ─────── USBNetwork (192.168.15.x, ~1.5ms) ───▶ │                                 │
│  evdev MT-B + gpio-keys      │                                                 │   MagicPad macOS Server (Swift) │
│  300 PPI e-ink desk clock    │                                                 │   Single-port HTTP + RFC 6455   │
└──────────────────────────────┘                                                 │   PointerPhysics + CGInputEngine│
                                                                                 │   CGEvent + Multi-Display Clamp │
┌──────────────────────────────┐        Wi-Fi LAN or Android adb reverse         │                                 │
│  iPhone / Android (Web/PWA)  │ ──────────────────────────────────────────────▶ │   Default port: :8765           │
│  OLED fullscreen touch UI    │                                                 └─────────────────────────────────┘
└──────────────────────────────┘
```

---

## Quick Start

> **Installing with an AI Agent?** Point Claude Code, Codex, Cursor, or Antigravity to [`AGENTS.md`](AGENTS.md) and ask: *"Read `AGENTS.md` and install MagicPad for my Mac and Kindle (or phone)."* It includes preflight checks, exact human-in-the-loop checkpoints (like macOS Accessibility), and hardware troubleshooting.

### 1. macOS Server

**Requirements:** macOS 13+ with Swift 6+ (`swift` CLI).

Run directly from source:

```bash
swift run MagicPad
```

Grant Accessibility permission once when prompted (**System Settings → Privacy & Security → Accessibility**) so macOS allows cursor, scroll, and keyboard injection.

#### Install as a background macOS app (`LaunchAgent`)

To build a standalone Release `.app` bundle (`~/Applications/MagicPad.app`, hidden from Dock) that starts automatically on login:

```bash
chmod +x scripts/install-macos-app.sh
./scripts/install-macos-app.sh
```

Then grant Accessibility permission once to `~/Applications/MagicPad.app`.

To uninstall the `LaunchAgent` later:

```bash
launchctl bootout "gui/$(id -u)" ~/Library/LaunchAgents/com.local.magicpad.plist
rm -f ~/Library/LaunchAgents/com.local.magicpad.plist
rm -rf ~/Applications/MagicPad.app
```

#### CLI Options

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--port <port>` | `8765` | Listening TCP port for HTTP + WebSocket |
| `--host <addr>` | `0.0.0.0` | Bind address (use `127.0.0.1` for USB loopback only) |
| `--rotate-token` | `false` | Regenerate `~/.config/magicpad/token` |
| `--no-qr` | `false` | Skip printing the terminal QR code |
| `--no-menubar` | `false` | Run headless without the macOS menu bar icon |
| `--no-telemetry` | `false` | Disable Mac system resource & optional T3 Code CLI telemetry |
| `--help`, `-h` | — | Print usage |

---

### 2. Use with iPhone / Android (Zero Install)

1. Make sure your phone and Mac are on the same trusted Wi-Fi network.
2. Scan the QR code printed by `MagicPad` (or open the LAN URL shown in the terminal).
3. Optional: Use **Add to Home Screen** in Safari / Chrome for a fullscreen experience without browser bars.
4. **Android USB wired mode** (lowest latency + enables browser Wake Lock on `127.0.0.1`):
   ```bash
   adb reverse tcp:8765 tcp:8765
   ```
   Then open `http://127.0.0.1:8765/#token=<your-token>` on the phone.

---

### 3. Use with a Jailbroken Kindle Oasis 2 (9th Gen)

See [kindle-client/README.md](kindle-client/README.md) for prerequisites (jailbroken Kindle + KUAL + USBNetwork). Once SSH (`root@192.168.15.244`) is reachable, build and deploy in one command:

```bash
chmod +x scripts/deploy-kindle.sh
./scripts/deploy-kindle.sh --autostart
```

---

## Gesture Reference

### Kindle Oasis 2 (Default: Landscape, Keys on Top — `--rotate 90 --three swipe --pinch apps`)

| Input | Action |
| :--- | :--- |
| **1-finger move / tap** | Move cursor / Left click (native double & triple-click supported) |
| **Double-tap + slide (Drag Lock)** | Two quick taps arm left-button Drag Lock (`clickState=1`, `0.65x` precision speed) → slide to select/drag (lift & reposition freely) → single tap to release without deselecting |
| **2-finger slide** | Natural inertial scrolling (vertical/horizontal axis-locked; swipe right/left for browser Back/Forward) |
| **2-finger tap** | Right click |
| **Multi-finger grab (inward)** | Open macOS **Apps / Launchpad** (no accidental zoom; pass `--pinch zoom` to restore `⌘+`/`⌘-`) |
| **Multi-finger spread (outward)** | Show Desktop |
| **3-finger swipe** | Over a window titlebar/top toolbar: smart window drag · elsewhere: Up Mission Control · Down App Exposé · Left/Right Switch Spaces (macOS natural direction) |
| **3-finger tap** | Middle click |
| **Left physical button** | Physical Left Click / Double-Click / Hold + 1-finger move to drag |
| **Right physical button** | Physical Right Click (`--right-btn missionControl` optional) |
| **Bottom 4 e-ink buttons** | `MISSION` · `< SPACE` · `SPACE >` · `APPS` |
| **Top-center `[ LIGHT:... ]` pill** | Tap to cycle Kindle frontlight: `OFF` / `LOW` / `MID` / `AUTO` (auto-brightness disabled by default; choice persisted) |
| **Hold both physical buttons (1.2s)** | Cleanly exit MagicPad and restore Kindle UI, frontlight, & auto-sleep |

### iPhone / Android Web Client

| Input | Action |
| :--- | :--- |
| **1-finger move / tap / double-tap & hold** | Move cursor / Left click / Drag |
| **2-finger tap / slide / pinch** | Right click / Continuous inertial scroll / Zoom (`⌘+`/`⌘-`) |
| **3-finger drag (default) or swipe** | Configurable in the `⚙` settings drawer |
| **4-finger swipe / tap** | Mission Control / App Exposé / Switch Spaces / Show Desktop |
| **Keyboard drawer (`⌨`)** | Send Unicode text (including CJK & Emoji) and macOS shortcuts |

---

## Security Model

- **Trusted network scope:** MagicPad serves plaintext HTTP/WebSocket without TLS to keep setup frictionless on private home LANs and USB point-to-point links. Do **not** expose port `8765` on untrusted public networks; use `--host 127.0.0.1` for USB-loopback-only usage or a dedicated USBNetwork subnet (`192.168.15.x`).
- **Authentication:** A 128-bit random token is persisted at `~/.config/magicpad/token` (`0700` dir, `0600` file, `O_NOFOLLOW`, constant-time verification). Pairing URLs pass the token in the `#token=` fragment (never sent in HTTP requests) and authenticate in the first WebSocket frame.
- **Browser CSWSH protection:** WebSocket upgrades with an `Origin` header are validated against the exact local host and bound port allowlist (including macOS `.local` mDNS hostnames).

---

## FAQ & Everyday Reconnection

- **What if my Mac reboots or I unplug/replug the Kindle USB cable?**
  - `com.local.magicpad` starts automatically at macOS login, macOS persists the `192.168.15.201` static IP for `RNDIS/Ethernet Gadget`, and `magicpad-kindle` uses read/write deadlines to reconnect automatically within ~1–3 seconds once USB is plugged back in.
- **What if I switch Wi-Fi networks or my router changes my Mac's IP?**
  - **Kindle USB mode is completely unaffected** because it uses a dedicated point-to-point USB link (`192.168.15.244` ↔ `192.168.15.201`).
  - **Phone Wi-Fi mode:** click the **MagicPad** icon in your macOS menu bar → **Copy Phone Pairing URL** (always uses your current LAN IP), or bookmark `http://<your-mac>.local:8765` on iOS/macOS via mDNS.
- **Why USB instead of Bluetooth on Kindle Oasis 2?**
  - Although Kindle Oasis 2 has Bluetooth hardware, Amazon's stock Bluetooth stack only supports A2DP audio output (headphones for Audible/VoiceView) and does not expose a Bluetooth HID peripheral profile. USBNetwork gives ~1.5 ms latency, continuous charging, and zero Wi-Fi/BT interference.

---

## Development & Testing

Run the macOS Swift test suite (45 tests covering RFC 6455 framing, Origin validation, protocol bounds, explicit `dragStart` click states, smart 3-finger titlebar drag & routing, telemetry parsing & polling, multi-display clamping, pointer physics, QR rendering, and session lease arbitration):

```bash
swift test
```

Run the Kindle Go client test suite with the race detector:

```bash
cd kindle-client
go test -race -count=1 ./...
```

---

## License

[MIT](LICENSE)
