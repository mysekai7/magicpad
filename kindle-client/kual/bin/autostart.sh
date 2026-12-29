#!/bin/sh
PID=/tmp/magicpad.pid
if [ -f "$PID" ] && kill -0 "$(cat "$PID" 2>/dev/null)" 2>/dev/null; then
  exit 0
fi
tries=0
while [ "$tries" -lt 24 ]; do
  if [ -f "$PID" ] && kill -0 "$(cat "$PID" 2>/dev/null)" 2>/dev/null; then
    exit 0
  fi
  if [ -f /mnt/us/extensions/magicpad/auto ] && \
     [ -x /mnt/us/extensions/magicpad/bin/magicpad-kindle ] && \
     [ -f /mnt/us/extensions/magicpad/token ] && \
     lsmod 2>/dev/null | grep -q g_ether; then
    exec /mnt/us/extensions/magicpad/bin/start.sh 90
  fi
  sleep 5
  tries=$((tries + 1))
done
exit 0
