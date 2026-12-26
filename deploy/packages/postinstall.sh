#!/bin/sh
# Package post-install: service user, data dir, env file, systemd reload.
set -e

if ! getent passwd harbormaster >/dev/null 2>&1; then
  useradd --system --home-dir /var/lib/harbormaster --shell /usr/sbin/nologin harbormaster 2>/dev/null \
    || adduser -S -h /var/lib/harbormaster -s /sbin/nologin harbormaster 2>/dev/null \
    || true
fi

install -d -o harbormaster -g harbormaster -m 0750 /var/lib/harbormaster
install -d -m 0755 /etc/harbormaster
if [ -f /etc/harbormaster/harbormaster.env.example ] && [ ! -f /etc/harbormaster/harbormaster.env ]; then
  cp /etc/harbormaster/harbormaster.env.example /etc/harbormaster/harbormaster.env
  chmod 0600 /etc/harbormaster/harbormaster.env
fi

if command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
fi

exit 0
