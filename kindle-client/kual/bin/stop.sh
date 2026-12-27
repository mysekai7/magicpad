#!/bin/sh
PID=/tmp/magicpad.pid
if [ -f "$PID" ]; then
  kill "$(cat "$PID")" 2>/dev/null || true
  rm -f "$PID"
fi
