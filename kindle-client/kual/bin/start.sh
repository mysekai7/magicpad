#!/bin/sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
PID=/tmp/magicpad.pid
LOG=/tmp/magicpad.log
LOCK=/tmp/magicpad.lock
mkdir "$LOCK" 2>/dev/null || exit 0
trap 'rmdir "$LOCK" 2>/dev/null || true' EXIT
if [ -f "$PID" ]; then
  OLD=$(cat "$PID" 2>/dev/null || true)
  if [ -n "$OLD" ] && kill -0 "$OLD" 2>/dev/null; then
    kill "$OLD" 2>/dev/null || true
    i=0
    while kill -0 "$OLD" 2>/dev/null && [ "$i" -lt 20 ]; do
      usleep 100000 2>/dev/null || sleep 1
      i=$((i + 1))
    done
    kill -9 "$OLD" 2>/dev/null || true
  fi
  rm -f "$PID"
fi
HOSTS=""
PORT=8765
DEBUG=${DEBUG:-1}
DOUBLE_TAP_DRAG=0
DRAG_LOCK=0
if [ -f /mnt/us/extensions/magicpad/config ]; then
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ""|\#*) ;;
      DEBUG=1) DEBUG=1;;
      DEBUG=0) DEBUG=0;;
      DOUBLE_TAP_DRAG=0) DOUBLE_TAP_DRAG=0;;
      DOUBLE_TAP_DRAG=1) DOUBLE_TAP_DRAG=1;;
      DRAG_LOCK=0) DRAG_LOCK=0;;
      DRAG_LOCK=1) DRAG_LOCK=1;;
      *:*)
        if [ -z "$HOSTS" ]; then HOSTS="$line"; else HOSTS="$HOSTS,$line"; fi
        ;;
    esac
  done < /mnt/us/extensions/magicpad/config
fi
[ -z "$HOSTS" ] && HOSTS="192.168.15.201:$PORT"
TOKEN=/mnt/us/extensions/magicpad/token
ROTATE=${1:-90}
THREE=${2:-swipe}
set -- "$ROOT/bin/magicpad-kindle" --host "$HOSTS" --port "$PORT" --token-file "$TOKEN" --rotate "$ROTATE" --three "$THREE" --log-file "$LOG"
[ "$DRAG_LOCK" = 1 ] && set -- "$@" --drag-lock
[ "$DOUBLE_TAP_DRAG" = 1 ] && set -- "$@" --double-tap-drag
[ "$DEBUG" = 1 ] && set -- "$@" --debug-stats
nohup "$@" >>"$LOG" 2>&1 &
echo $! >"$PID"
