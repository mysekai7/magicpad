#!/bin/sh
set -eu

REPO_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
KINDLE_IP="${KINDLE_IP:-192.168.15.244}"
MAC_IP="${MAC_IP:-192.168.15.201}"
WIFI_IP="${WIFI_IP-$(ipconfig getifaddr en0 2>/dev/null || true)}"
PORT="${PORT:-8765}"
ROTATE="${ROTATE:-90}"
THREE="${THREE:-swipe}"
TOKEN_FILE="${TOKEN_FILE:-$HOME/.config/magicpad/token}"
AUTOSTART=0

for arg in "$@"; do
  case "$arg" in
    --autostart) AUTOSTART=1 ;;
    --help|-h)
      echo "Usage: $0 [--autostart]"
      echo "Env vars: KINDLE_IP=192.168.15.244 MAC_IP=192.168.15.201 PORT=8765 ROTATE=90 THREE=swipe"
      exit 0
      ;;
    *) echo "Unknown option: $arg" >&2; exit 2 ;;
  esac
done

if [ ! -f "$TOKEN_FILE" ]; then
  echo "Token file not found at $TOKEN_FILE. Start MagicPad on macOS once first." >&2
  exit 1
fi

echo "Building magicpad-kindle (linux/arm GOARM=7)..."
(cd "$REPO_ROOT/kindle-client" && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/magicpad-kindle .)

SSH_ARGS="-o StrictHostKeyChecking=accept-new -o ConnectTimeout=5"

echo "Deploying to Kindle at root@$KINDLE_IP..."
# shellcheck disable=SC2086
ssh $SSH_ARGS "root@$KINDLE_IP" 'mkdir -p /mnt/us/extensions/magicpad/bin && (/mnt/us/extensions/magicpad/bin/stop.sh 2>/dev/null || true); i=0; while ps | grep -v grep | grep -q magicpad-kindle && [ "$i" -lt 20 ]; do usleep 100000 2>/dev/null || sleep 1; i=$((i+1)); done'
# shellcheck disable=SC2086
scp $SSH_ARGS "$REPO_ROOT/kindle-client/kual/config.xml" "$REPO_ROOT/kindle-client/kual/menu.json" "root@$KINDLE_IP:/mnt/us/extensions/magicpad/"
# shellcheck disable=SC2086
scp $SSH_ARGS \
  "$REPO_ROOT/kindle-client/kual/bin/start.sh" \
  "$REPO_ROOT/kindle-client/kual/bin/stop.sh" \
  "$REPO_ROOT/kindle-client/kual/bin/autostart.sh" \
  "$REPO_ROOT/kindle-client/build/magicpad-kindle" \
  "root@$KINDLE_IP:/mnt/us/extensions/magicpad/bin/"
# shellcheck disable=SC2086
scp $SSH_ARGS "$TOKEN_FILE" "root@$KINDLE_IP:/mnt/us/extensions/magicpad/token"

# shellcheck disable=SC2086
ssh $SSH_ARGS "root@$KINDLE_IP" "
  {
    printf '%s:%s\n' '$MAC_IP' '$PORT'
    if [ -n '$WIFI_IP' ] && [ '$WIFI_IP' != '$MAC_IP' ]; then
      printf '%s:%s\n' '$WIFI_IP' '$PORT'
    fi
  } > /mnt/us/extensions/magicpad/config
  chmod +x /mnt/us/extensions/magicpad/bin/magicpad-kindle \
           /mnt/us/extensions/magicpad/bin/start.sh \
           /mnt/us/extensions/magicpad/bin/stop.sh \
           /mnt/us/extensions/magicpad/bin/autostart.sh
"

if [ "$AUTOSTART" -eq 1 ]; then
  echo "Enabling USBNetwork and MagicPad boot auto-start on Kindle..."
  # shellcheck disable=SC2086
  ssh $SSH_ARGS "root@$KINDLE_IP" '
    touch /mnt/us/usbnet/auto /mnt/us/extensions/magicpad/auto
    rm -f /mnt/us/usbnet/DISABLED_auto
    if [ -f /mnt/us/usbnet/bin/usbnetwork ]; then
      if [ ! -f /mnt/us/usbnet/bin/usbnetwork.orig ]; then
        cp /mnt/us/usbnet/bin/usbnetwork /mnt/us/usbnet/bin/usbnetwork.orig
      fi
      if ! grep -q "magicpad/bin/autostart.sh" /mnt/us/usbnet/bin/usbnetwork; then
        sed -i "s|^    usbms_to_usbnet$|    usbms_to_usbnet\n    if [ -f /mnt/us/extensions/magicpad/auto ] \\&\\& [ -x /mnt/us/extensions/magicpad/bin/autostart.sh ]; then /mnt/us/extensions/magicpad/bin/autostart.sh >/dev/null 2>\\&1 \\& fi|" /mnt/us/usbnet/bin/usbnetwork
      fi
    fi
  '
fi

echo "Starting MagicPad on Kindle (rotate=$ROTATE three=$THREE)..."
# shellcheck disable=SC2086
ssh $SSH_ARGS "root@$KINDLE_IP" "/mnt/us/extensions/magicpad/bin/start.sh '$ROTATE' '$THREE'"
echo "Done!"
