# AGENTS.md — MagicPad Setup and Operations Runbook

MagicPad turns a jailbroken **Kindle Oasis 2 / 9th Gen** into a low-latency macOS Magic Trackpad and an e-ink telemetry dashboard. The supported client is Kindle-only.

## Guardrails

- Never leak secrets or personal network data. Do not echo, log, paste, or commit `~/.config/magicpad/token`, private SSH keys, or machine-specific LAN addresses.
- Respect macOS TCC boundaries. Never modify Accessibility/TCC databases programmatically; stop and ask the user to grant permission in System Settings.
- `scripts/install-macos-app.sh` ad-hoc signs `~/Applications/MagicPad.app`. Every rebuild changes its CDHash. After each rebuild, remove the old MagicPad entry in **System Settings → Privacy & Security → Accessibility** and add the rebuilt app again.
- Verify the Network.framework listener and Kindle connection with `netstat -an -p tcp | grep 8765`, not `lsof`.
- Never fabricate Kindle jailbreak binaries. If the Kindle is not jailbroken, direct the user to [kindlemodding.org](https://kindlemodding.org) and wait for jailbreak + KUAL + USBNetwork.

## Repository Map

| Path | Role |
| :--- | :--- |
| `Sources/MagicPadCore/` | Swift server: WebSocket, protocol, titlebar detection, pointer physics, `CGEvent` injection, token/CLI config, and telemetry. |
| `Sources/MagicPad/` | Native macOS menu bar entry point and status UI. |
| `Tests/MagicPadTests/MagicPadTests.swift` | Swift XCTest suite, including titlebar and scroll routing tests. |
| `kindle-client/` | Zero-dependency Go ARMv7 client: evdev multitouch, gesture engine, WebSocket failover, e-ink dashboard, telemetry, and frontlight control. |
| `kindle-client/kual/` | KUAL metadata and lifecycle scripts. |
| `scripts/install-macos-app.sh` | Builds and installs the signed menu bar app and LaunchAgent. |
| `scripts/deploy-kindle.sh` | Cross-compiles and deploys the Kindle client. |

## Preflight

```bash
sw_vers
swift --version
go version 2>/dev/null || echo "Go not installed (needed for Kindle client)"
netstat -an -p tcp | grep 8765 || true
```

## Install the macOS Server

```bash
chmod +x scripts/install-macos-app.sh
./scripts/install-macos-app.sh
```

Then grant Accessibility permission to `~/Applications/MagicPad.app`. Remove and re-add the entry after every rebuild because the ad-hoc signature changes.

Expected server verification:

```bash
sleep 1
netstat -an -p tcp | grep 8765
ls -la ~/.config/magicpad/token
```

Do not read the token contents into chat or logs. The server accepts the authenticated `/ws` upgrade; all other HTTP paths return `404 Not Found`.

## Deploy to a Jailbroken Kindle Oasis 2

### Detect USBNetwork

```bash
ioreg -p IOUSB -w0 -l | grep -i -E "Kindle|RNDIS|Ethernet Gadget" || true
networksetup -listallhardwareports
ls -la /Volumes | grep -i kindle || true
```

If no USB device appears, use a data-capable cable. If `/Volumes/Kindle` is mounted, eject it and enable USBNetwork only after the required jailbreak components are installed. Do not guess or fabricate jailbreak files.

Check the Mac USBNetwork interface without exposing unrelated network information:

```bash
networksetup -getinfo "RNDIS/Ethernet Gadget"
```

The interface should use the setup's private point-to-point address and an appropriate `/24` mask with no gateway. Ask the user before changing system network settings.

### Verify Kindle prerequisites

```bash
ssh -o ConnectTimeout=5 root@<kindle-address> '
  uname -a
  ls -l /mnt/us/usbnet/bin/fbink
  grep -E "^(N: Name=|H: Handlers=)" /proc/bus/input/devices
'
```

Expected Oasis 2 devices include `cyttsp5_mt` and `gpio-keys`, plus `/mnt/us/usbnet/bin/fbink`.

### Build, deploy, and start

```bash
chmod +x scripts/deploy-kindle.sh
./scripts/deploy-kindle.sh --autostart
```

For manual KUAL launch, omit `--autostart`. Useful overrides include `ROTATE=0|90|180|270`, `WIFI_IP=<private-mac-address>` (or empty to disable failover), and `PORT=<port>`.

### Verify

```bash
sleep 2
netstat -an -p tcp | grep 8765
ssh -o ConnectTimeout=5 root@<kindle-address> 'ps | grep magicpad-kindle | grep -v grep'
```

The Kindle should show its clock, frontlight pill, connection badge, and telemetry. The client also applies four Kindle-only power states: active, wireless idle (frontlight/telemetry throttling), disconnected standby, and low-battery sleep (screensaver-safe, with full redraw on recovery).

## Smart Two-Finger Gesture

The 2-finger slide is routed at the macOS server boundary:

- If the cursor is over a draggable titlebar/header, the server starts a left-button window drag and applies pointer physics at the Kindle's compensated speed.
- Else it sends normal continuous scrolling with axis lock and inertial momentum.
- Holding two fingers for at least 200ms before sliding while the macOS cursor is an I-beam starts left-button text selection. A stationary two-finger tap remains a right click.
- Detection uses the frontmost layer-0 `CGWindowListCopyWindowInfo` frame first, then an 80ms Accessibility enrichment walk of up to 16 parents. Native AppKit titlebars/toolbars and Chromium/Electron/T3 Code top chrome are supported.
- Full-screen/display-sized windows, desktop elements, traffic-light buttons, and text/search/combo/text-area/menu/scrollbar/slider controls are rejected for window dragging. Hold selection may target editable text or selectable static text.

3-finger swipe/drag protocol and routing are removed. 3-finger tap remains middle click; multi-finger grab/spread remain Apps/Show Desktop. The legacy `--three` flag remains a no-op for script compatibility. Legacy drag-lock is opt-in with `DRAG_LOCK=1` or `--drag-lock`.

## Adapting Other Kindle Models

MagicPad is verified on Oasis 2 (`1264×1680`, `cyttsp5_mt`, `gpio-keys`). For another jailbroken ARMv7 model, inspect input devices and display dimensions, test touch with `--no-display`, and update the raw panel constants only after observing the device.

## Troubleshooting

| Symptom | Likely cause | Fix |
| :--- | :--- | :--- |
| Cursor/clicks/scroll do nothing after a rebuild | Accessibility permission is tied to the old ad-hoc CDHash | Remove MagicPad in Accessibility and add the rebuilt `~/Applications/MagicPad.app` |
| Kindle SSH times out | USB cable, USBNetwork mode, or interface configuration issue | Check USB enumeration, enable USBNetwork, and inspect the RNDIS interface with the user |
| `lsof` shows only `LISTEN` | Network.framework connection visibility | Use `netstat -an -p tcp | grep 8765` |
| Kindle falls back to Wi-Fi | USB link temporarily unavailable | Reconnect the data cable and verify the configured private USB interface |
| Kindle UI remains paused | Abnormal termination left `awesome` or Pillow paused | Restore them over an authorized SSH session using the Kindle's normal recovery commands |
| Auth error after token rotation | Kindle has the previous token | Re-run deploy; never print the token |

## Self-Diagnostic Doctor

Run the read-only doctor against the live Mac and Kindle, or inspect an archived log without live probes:

```bash
./scripts/magicpad-doctor.py
./scripts/magicpad-doctor.py --log-file /tmp/magicpad.log
./scripts/magicpad-doctor.py --json --quiet-ok
```

`--json` emits a structured report for scheduled checks. `--quiet-ok` suppresses output when the report is healthy. The doctor never reads `~/.config/magicpad/token` and redacts personal LAN addresses (keeping only `192.168.15.*` USBNetwork and loopback).

## Verification Gates

```bash
swift test
swift build -c release
(cd kindle-client && go test -race -count=1 ./...)
(cd kindle-client && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/magicpad-kindle .)
git diff --check
git status -s
```

Do not install or deploy as part of a code change unless explicitly requested. Do not commit `.build/`, `kindle-client/build/`, tokens, or personal network data.
