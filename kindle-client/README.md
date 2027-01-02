# MagicPad Kindle Client (`magicpad-kindle`)

A zero-dependency Go client that turns a jailbroken **Kindle Oasis 2 (9th Gen / KOA2, ARMv7 Linux)** into a low-latency USB-wired macOS Magic Trackpad and minimalist 300 PPI e-ink desk clock.

## Verified Hardware

- **Device:** Kindle Oasis 2 (9th Gen, `KOA2`, firmware `5.15.1.1`)
- **CPU / OS:** ARMv7 Cortex-A7 (`armv7l`, Linux `4.1.15-lab126`)
- **Touchscreen:** `cyttsp5_mt` (`/dev/input/event9`, `1264x1680`, Linux Multitouch Protocol B)
- **Physical Buttons:** `gpio-keys` (`/dev/input/event4`, `KEY_PAGEUP=104`, `KEY_PAGEDOWN=109`)
- **Display Tool:** `fbink` (bundled with NiLuJe's USBNetwork package at `/mnt/us/usbnet/bin/fbink`)

Other capacitive Kindle models running ARMv7 Linux + `fbink` can also work by overriding `--touch-dev` / `--keys-dev` and adjusting raw dimensions in `orientation.go`.

---

## Prerequisites on Kindle

1. A jailbroken Kindle (e.g. via [KindleModding](https://kindlemodding.org) — WinterBreak / LanguageBreak).
2. **MRPI**, **KUAL**, and NiLuJe's **USBNetwork** installed.
3. USBNetwork enabled (`;un` in the Kindle search bar) and your Mac's `RNDIS/Ethernet Gadget` interface configured with static IP `192.168.15.201` / netmask `255.255.255.0` (no default gateway) to reach the Kindle at `192.168.15.244`.

---

## Build & Deploy

### One-Command Deploy (Recommended)

From the repository root (after starting MagicPad once on macOS to generate `~/.config/magicpad/token`):

```bash
chmod +x scripts/deploy-kindle.sh
./scripts/deploy-kindle.sh --autostart
```

Omit `--autostart` if you prefer launching MagicPad manually from KUAL instead of automatically on Kindle boot.

### Manual Cross-Compile & Deploy

### 1. Cross-compile for ARMv7 Linux

```bash
cd kindle-client
GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" -o build/magicpad-kindle .
```

### 2. Deploy the binary and KUAL extension over SSH

```bash
ssh root@192.168.15.244 'mkdir -p /mnt/us/extensions/magicpad/bin'
scp kual/config.xml kual/menu.json root@192.168.15.244:/mnt/us/extensions/magicpad/
scp kual/bin/start.sh kual/bin/stop.sh kual/bin/autostart.sh build/magicpad-kindle \
  root@192.168.15.244:/mnt/us/extensions/magicpad/bin/
scp ~/.config/magicpad/token root@192.168.15.244:/mnt/us/extensions/magicpad/token
ssh root@192.168.15.244 '
  printf "192.168.15.201:8765\n" > /mnt/us/extensions/magicpad/config
  chmod +x /mnt/us/extensions/magicpad/bin/magicpad-kindle \
           /mnt/us/extensions/magicpad/bin/start.sh \
           /mnt/us/extensions/magicpad/bin/stop.sh \
           /mnt/us/extensions/magicpad/bin/autostart.sh
'
```

### 3. Launch

- From **KUAL**: open **KUAL → MagicPad → Start MagicPad (Landscape - Keys Top)** (or choose Keys Bottom / Portrait).
- Or directly via SSH:
  ```bash
  ssh root@192.168.15.244 '/mnt/us/extensions/magicpad/bin/start.sh 90'
  ```

### Optional: Appliance Mode (Auto-start on Kindle Boot)

If your Kindle is dedicated to being a trackpad:

1. Enable NiLuJe USBNetwork auto-start on boot:
   ```bash
   ssh root@192.168.15.244 'touch /mnt/us/usbnet/auto /mnt/us/extensions/magicpad/auto'
   ```
2. Invoke `/mnt/us/extensions/magicpad/bin/autostart.sh >/dev/null 2>&1 &` right after `usbms_to_usbnet` in `/mnt/us/usbnet/bin/usbnetwork` (no rootfs modification required).

---

## Power saving

The Kindle client continuously reads its local battery/USB sysfs status and applies four power states without changing gesture or telemetry protocols: active, wireless idle, disconnected standby, and low-battery sleep. Wireless idle disables the frontlight and suppresses telemetry redraws while keeping a five-minute clock refresh; disconnected standby renders a static `STANDBY` screen; low-battery sleep stops fbink updates, suspends WebSocket reconnects, and restores the display with a full redraw after charging or recovery. The top-right status includes a local `BAT`/`CHG` percentage badge when sysfs power data is available. USB reconnects interrupt Wi-Fi backoff immediately.

## CLI Flags

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--host` | `192.168.15.201` | Mac server IP or comma-separated failover list (e.g. `192.168.15.201:8765,192.168.0.10:8765` for USB-first + Wi-Fi fallback with automatic USB reclaim) |
| `--port` | `8765` | Mac MagicPad server port |
| `--token` / `--token-file` | `/mnt/us/extensions/magicpad/token` | Auth token matching `~/.config/magicpad/token` on Mac |
| `--rotate` | `90` | Screen orientation (`0`: portrait keys right, `90`: landscape keys top, `180`: portrait keys left, `270`: landscape keys bottom) |
| `--scale` | `1.15` | Pointer movement scale factor |
| `--three` | `swipe` | Backward-compatible no-op retained for existing launch scripts |
| `--pinch` | `apps` | Multi-finger grab/spread mode: `apps` (Grab → Apps, Spread → Show Desktop) or `zoom` (`⌘+`/`⌘-`) |
| `--right-btn` | `right` | Secondary physical button: `right` or `missionControl` |
| `--drag-lock` | `false` (opt-in via `DRAG_LOCK=1` in `config`) | Legacy macOS-style double-tap Drag Lock: 2 quick taps + slide locks clean `clickState=1` drag at `0.65x` precision speed; tap once to release without deselecting (superseded by 2-finger hold + drag over I-beam cursors) |
| `--double-tap-drag` | `false` | Legacy immediate tap-and-a-half drag (superseded by `--drag-lock`) |
| `--tz-offset` | `8` | Clock UTC offset in hours (e.g. `8` for UTC+8, `0` for UTC, `-5` for EST) |
| `--light` | `low` | Initial frontlight preset (`off`, `low`, `mid`, `auto`; auto-sensing disabled unless `auto`; persisted on tap) |
| `--light-file` | `/mnt/us/extensions/magicpad/light_mode` | File used to persist the user's chosen frontlight preset |
| `--touch-dev` / `--keys-dev` | auto-detect | Override `/dev/input/eventX` paths |
| `--no-display` | `false` | Disable e-ink UI rendering and window manager pause |
| `--log-file` | `""` (`stderr`, `/tmp/magicpad.log` in `start.sh`) | Path for privacy-safe lifecycle and stats logs (capped at 64 KiB in place) |
| `--debug-stats` | `false` (enabled in `start.sh`) | Log privacy-safe aggregate touch/gesture counters every 60s when active (disable via `DEBUG=0` in `config`) |

---

## Testing

```bash
go test -race -count=1 -v ./...
```
