# AGENTS.md — AI Agent Setup & Operations Runbook for MagicPad

This file is written for AI coding agents (Claude Code, Codex, Cursor, Antigravity, OpenCode, etc.) helping a user install, configure, troubleshoot, or modify **MagicPad**.

MagicPad turns an idle **Kindle (verified on Kindle Oasis 2 / 9th Gen)**, **iPhone**, or **Android phone** into a low-latency macOS Magic Trackpad with zero third-party dependencies.

---

## 1. Guardrails & Boundaries

- **Never leak secrets or personal network data**: Never echo, log, paste into chat, or commit `~/.config/magicpad/token`, private SSH keys, or personal LAN IPs.
- **Respect macOS TCC boundaries**: Never attempt to programmatically tamper with macOS TCC/Accessibility databases. Always pause at the Accessibility checkpoint and ask the user to grant permission in System Settings.
- **Rebuild TCC caveat**: `scripts/install-macos-app.sh` ad-hoc signs `~/Applications/MagicPad.app` (`codesign --sign -`). Every rebuild changes the binary's CDHash, which causes macOS to silently drop `CGEvent` injection even if the checkbox still appears checked. After every macOS rebuild, instruct the user to **`-` remove** the old `MagicPad` entry in Accessibility and **`+` re-add** `~/Applications/MagicPad.app`.
  - **Kindle-only updates** (`./scripts/deploy-kindle.sh`) do **not** invalidate macOS Accessibility.
- **Verify connections with `netstat`, not `lsof`**: The macOS server uses Apple's `Network.framework` (`NWListener`). `lsof -iTCP:8765` often shows only `LISTEN` and hides established connections. Always use `netstat -an -p tcp | grep 8765`.
- **Never fabricate Kindle jailbreak binaries**: If the user's Kindle is not jailbroken yet, direct them to [kindlemodding.org](https://kindlemodding.org) and wait for them to complete jailbreak + KUAL + USBNetwork.

---

## 2. Repository Map

| Path | Role |
| :--- | :--- |
| `Sources/MagicPadCore/` | Swift macOS server: HTTP + RFC 6455 WebSocket (`Server.swift`, `WebSocketFraming.swift`), protocol (`Protocol.swift`), pointer acceleration & multi-display clamping (`DisplayGeometry.swift`), `CGEvent` injection (`InputEngine.swift`), token & CLI config (`Config.swift`), terminal QR (`QRCode.swift`). |
| `Sources/MagicPad/` | Entry point (`main.swift`) and native macOS `NSStatusItem` menu bar UI (`MenuBar.swift`). |
| `Sources/MagicPadCore/Resources/Web/` | Zero-build vanilla HTML/CSS/JS trackpad client for iPhone & Android. |
| `Tests/MagicPadTests/MagicPadTests.swift` | macOS Swift XCTest suite (`swift test`). |
| `kindle-client/` | Zero-dependency Go client cross-compiled for ARMv7 Linux (`evdev` MT-B + `gpio-keys`, gesture engine, dual-mode USB+Wi-Fi WebSocket failover, 300 PPI e-ink desk clock via `fbink`, frontlight control). |
| `kindle-client/kual/` | KUAL extension metadata (`config.xml`, `menu.json`) and Kindle lifecycle scripts (`start.sh`, `stop.sh`, `autostart.sh`). |
| `scripts/install-macos-app.sh` | Builds release Swift binary, packages `~/Applications/MagicPad.app`, and installs LaunchAgent `~/Library/LaunchAgents/com.local.magicpad.plist`. |
| `scripts/deploy-kindle.sh` | Cross-compiles `magicpad-kindle` (`linux/arm GOARM=7`), pushes binary/KUAL scripts/token/dual-mode config over SSH, optionally enables boot auto-start (`--autostart`), and launches it. |

---

## 3. Step 0 — Read-Only Preflight

Run these checks before installing anything:

```bash
sw_vers
swift --version
go version 2>/dev/null || echo "Go not installed (only needed for Kindle client)"
netstat -an -p tcp | grep 8765 || true
```

Determine which setup track(s) the user needs (ask concisely if unclear):
- **Track A**: macOS Server + Menu Bar App (required for all clients).
- **Track B**: iPhone / Android phone over Wi-Fi (or Android USB `adb reverse`).
- **Track C**: Jailbroken Kindle (Oasis 2 verified; see Section 7 for other models).

---

## 4. Track A — Install macOS Server

### 4.1 Build and install LaunchAgent app

```bash
chmod +x scripts/install-macos-app.sh
./scripts/install-macos-app.sh
```

### 4.2 Verify server startup

```bash
sleep 1
netstat -an -p tcp | grep 8765
ls -la ~/.config/magicpad/token
```

Expected:
- `*.8765 ... LISTEN` is active.
- `~/.config/magicpad/token` exists with mode `-rw-------` (do **not** `cat` it).

### 4.3 HUMAN CHECKPOINT — Grant Accessibility Permission

Pause and instruct the user:
1. Look for the **MagicPad** icon in the macOS top menu bar (shows `⚠` until authorized).
2. Click it → **Open Accessibility Settings** (or open **System Settings → Privacy & Security → Accessibility**).
3. If `MagicPad` is already listed from a previous install, select it and click **`-`** to remove the stale signature first.
4. Click **`+`** and select `~/Applications/MagicPad.app`, then enable its switch.

---

## 5. Track B — Pair iPhone or Android (Zero Install)

1. Confirm Mac and phone are on the same trusted Wi-Fi network.
2. Tell the user to click the **MagicPad** menu bar icon → **Copy Phone Pairing URL** (or run `swift run MagicPad` once in terminal to display a scannable QR code).
3. Open the URL on the phone (Safari on iOS / Chrome on Android). Optional: **Add to Home Screen** for fullscreen mode.
4. **Android USB wired mode (optional, lowest latency)**:
   ```bash
   adb reverse tcp:8765 tcp:8765
   ```
   Then open `http://127.0.0.1:8765` on the Android phone and pair with the token from the menu bar URL.

---

## 6. Track C — Deploy to a Jailbroken Kindle (Oasis 2 / KOA2)

### 6.1 Verify Go toolchain on Mac

```bash
go version
```

If Go is missing, install it (e.g., `brew install go`) after confirming with the user.

### 6.2 Detect Kindle USB state

```bash
ioreg -p IOUSB -w0 -l | grep -i -E "Kindle|RNDIS|Ethernet Gadget" || true
networksetup -listallhardwareports
ls -la /Volumes | grep -i kindle || true
```

Branch on what you observe:
- **No USB device appears at all**: The USB cable is likely **charge-only** (no data lines). Ask the user to switch to a data-capable USB cable and replug.
- **`/Volumes/Kindle` is mounted (USB Mass Storage mode)**:
  - If the Kindle is **not jailbroken yet**: **HUMAN CHECKPOINT** — direct the user to [kindlemodding.org](https://kindlemodding.org) to install Jailbreak + Hotfix + MRPI + KUAL + NiLuJe USBNetwork, then enable USBNetwork (`;un` in the Kindle search bar).
  - If USBNetwork is **already installed**: eject `/Volumes/Kindle` (`diskutil eject /Volumes/Kindle`) and ask the user to enable USBNetwork (`;un` or KUAL → USBNetwork → Toggle USBNetwork).
- **`RNDIS/Ethernet Gadget` appears in `networksetup -listallhardwareports`**: Proceed to 6.3.

### 6.3 Configure Mac USBNetwork static IP (no gateway)

Check the interface configuration:

```bash
networksetup -getinfo "RNDIS/Ethernet Gadget"
```

If the IP address is not `192.168.15.201` (with subnet mask `255.255.255.0` and **empty Router** so it never hijacks internet traffic), configure it:

```bash
networksetup -setmanual "RNDIS/Ethernet Gadget" 192.168.15.201 255.255.255.0
```

(If macOS requires admin elevation, ask the user or run with `sudo` via an authorized channel.)

### 6.4 Verify SSH and Kindle hardware prerequisites

```bash
ssh -o ConnectTimeout=5 root@192.168.15.244 '
  uname -a
  ls -l /mnt/us/usbnet/bin/fbink
  grep -E "^(N: Name=|H: Handlers=)" /proc/bus/input/devices
'
```

Expected on Kindle Oasis 2:
- `armv7l` Linux kernel
- `/mnt/us/usbnet/bin/fbink` present
- Input devices include `cyttsp5_mt` (touchscreen) and `gpio-keys` (page-turn buttons)

If SSH prompts for a password and the user wants passwordless deploy, install their public key (`~/.ssh/id_ed25519.pub`) into `/mnt/us/usbnet/etc/authorized_keys` on the Kindle.

### 6.5 Cross-compile, deploy, and start

Ask whether the user wants Kindle boot auto-start (`--autostart`, dedicated appliance mode) or manual launch from KUAL:

```bash
chmod +x scripts/deploy-kindle.sh
# Dedicated appliance mode (auto-starts on Kindle reboot):
./scripts/deploy-kindle.sh --autostart
# Or manual KUAL launch only:
./scripts/deploy-kindle.sh
```

Useful environment overrides for `deploy-kindle.sh`:
- `ROTATE=90` (`0`, `90`, `180`, `270`)
- `THREE=swipe` (`swipe` or `drag`)
- `WIFI_IP=<mac-lan-ip>` (defaults to `ipconfig getifaddr en0`; set `WIFI_IP=""` to disable Wi-Fi failover)

### 6.6 Verify end-to-end live connection

```bash
sleep 2
netstat -an -p tcp | grep 8765
ssh -o ConnectTimeout=5 root@192.168.15.244 'ps | grep magicpad-kindle | grep -v grep'
```

Expected:
- `192.168.15.201.8765  192.168.15.244.<port>  ESTABLISHED`
- `magicpad-kindle` process running on Kindle
- Kindle e-ink screen shows the centered desk clock, `[ LIGHT:... ]` pill at top, `USB CONNECTED` badge, and bottom shortcut bar (`MISSION` / `< SPACE` / `SPACE >` / `APPS`).

---

## 7. Adapting for Other Kindle Models

MagicPad is verified on **Kindle Oasis 2 (1264×1680, `cyttsp5_mt`, `gpio-keys`)**. To adapt another jailbroken ARMv7 Kindle (e.g., Paperwhite, Voyage, Oasis 3):

1. Inspect input devices over SSH:
   ```bash
   ssh root@192.168.15.244 'grep -E "^(N: Name=|H: Handlers=)" /proc/bus/input/devices'
   ```
2. Query display dimensions via `fbink -e`.
3. Test touch input with `--touch-dev /dev/input/eventX --no-display` first (if the model has no physical page-turn buttons, check `kindle-client/main.go` so `--keys-dev` is optional or points to power/dummy input).
4. Update raw screen constants in `kindle-client/orientation.go` and `kindle-client/display.go` to match the panel's native resolution.

---

## 8. Troubleshooting Playbook

| Symptom | Root Cause | Fix |
| :--- | :--- | :--- |
| **`APPS` bottom button works, but cursor / clicks / scroll do nothing** | macOS Accessibility TCC invalidated after rebuilding `MagicPad.app` (`NSWorkspace` still works while `CGEvent` is silently dropped). | Ask user to open System Settings → Accessibility → **`-` remove `MagicPad`** → **`+` re-add `~/Applications/MagicPad.app`**. |
| **`ssh root@192.168.15.244` times out** | Charge-only USB cable, Kindle still in USB Drive mode, or `RNDIS/Ethernet Gadget` IP not set to `192.168.15.201`. | Check `ioreg` & `networksetup -getinfo "RNDIS/Ethernet Gadget"`; verify Kindle has USBNetwork enabled (`;un`). |
| **`lsof -iTCP:8765` only shows `LISTEN` even though Kindle is working** | `Network.framework` uses kernel nexus flows hidden from `lsof`. | Use `netstat -an -p tcp | grep 8765` instead. |
| **Kindle connects over Wi-Fi (`WIFI CONNECTED`) instead of USB** | USB link `192.168.15.201:8765` unreachable or cable unplugged. | Replug data cable and confirm `192.168.15.201` on `RNDIS/Ethernet Gadget`; Kindle automatically reclaims USB within ~8s. |
| **Kindle UI / status bar stuck after abnormal termination** | `awesome` WM paused or `pillow` / `preventScreenSaver` left disabled. | Run over SSH: `ssh root@192.168.15.244 'killall -CONT awesome; lipc-set-prop com.lab126.pillow disableEnablePillow enable; lipc-set-prop com.lab126.powerd preventScreenSaver 0'`. |
| **Auth errors in `~/Library/Logs/magicpad.log`** | Token rotated on Mac without re-syncing to Kindle. | Re-run `./scripts/deploy-kindle.sh` (re-copies `~/.config/magicpad/token` securely over `scp`). |

---

## 9. Development & Verification Gates

Before committing or deploying code changes:

```bash
# 1. macOS Swift tests
swift test

# 2. Kindle Go tests with race detector
(cd kindle-client && go test -race -count=1 ./...)

# 3. Cross-compile check for Kindle ARMv7
(cd kindle-client && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/magicpad-kindle .)

# 4. Diff hygiene (no whitespace errors, no accidental secrets or build artifacts)
git status -s
git diff --check
```

Do not commit `.build/`, `kindle-client/build/`, tokens, or machine-specific LAN IPs.
