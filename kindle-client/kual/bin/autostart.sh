#!/bin/sh
PID=/tmp/magicpad.pid
sleep 15
if [ -f "$PID" ] && kill -0 "$(cat "$PID" 2>/dev/null)" 2>/dev/null; then
  exit 0
fi
[ -f /mnt/us/extensions/magicpad/auto ] || exit 0
exec /mnt/us/extensions/magicpad/bin/start.sh 90 swipe
