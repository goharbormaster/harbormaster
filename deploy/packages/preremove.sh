#!/bin/sh
# Package pre-remove: stop the service before files disappear
# (deb: remove|upgrade|purge, rpm: 0|1, apk: no argument).
if [ "$1" = "remove" ] || [ "$1" = "purge" ] || [ "$1" = "0" ] || [ -z "$1" ]; then
  if command -v systemctl >/dev/null 2>&1; then
    systemctl stop harbormaster.service >/dev/null 2>&1 || true
    systemctl disable harbormaster.service >/dev/null 2>&1 || true
  fi
fi
exit 0
