#!/usr/bin/env bash
# Salah Screen automatic updater for Linux and Raspberry Pi.
# Runs once a day from salah-screen-update.timer. It downloads the newest release,
# checks its SHA256 checksum, tests the binary as an unprivileged user, swaps it and restarts the service.
set -euo pipefail
REPO="${SALAH_REPO:-samadfm/salah-screen}"
[[ "$REPO" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]] || { echo "Invalid SALAH_REPO"; exit 1; }
BIN=/opt/salah-screen/salah-screen
case "$(uname -m)" in
  x86_64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; armv7l|armv6l) ARCH=armv7;; *) exit 0;;
esac
JSON=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest") || { echo "Could not reach GitHub"; exit 0; }
LATEST=$(printf '%s\n' "$JSON" | grep -o '"tag_name": *"[^"]*"' | head -n1 | cut -d'"' -f4 || true)
[ -n "$LATEST" ] || { echo "Could not read the latest version"; exit 0; }
[[ "$LATEST" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.]+)?$ ]] || { echo "Invalid release tag $LATEST"; exit 1; }
CURRENT=$("$BIN" -version 2>/dev/null | awk '{print $NF}' || true)
if [ "$LATEST" = "$CURRENT" ]; then echo "Up to date ($CURRENT)"; exit 0; fi
mkdir -p /opt/salah-screen
chmod 755 /opt/salah-screen
TMP=$(mktemp -d /opt/salah-screen/.update.XXXXXX)
trap 'rm -rf "$TMP"' EXIT
chmod 755 "$TMP"
NAME="salah-screen-linux-$ARCH"
curl -fsSL "https://github.com/$REPO/releases/download/$LATEST/$NAME" -o "$TMP/$NAME"
curl -fsSL "https://github.com/$REPO/releases/download/$LATEST/SHA256SUMS.txt" -o "$TMP/SHA256SUMS.txt"
(cd "$TMP" && grep -E "^[a-fA-F0-9]{64}  ?\\*?$NAME\$" SHA256SUMS.txt | sha256sum -c -) || { echo "Checksum failed, update skipped"; exit 1; }
chmod 755 "$TMP/$NAME"
SVC_USER=_salahscreen
if ! id "$SVC_USER" >/dev/null 2>&1; then
  if id salah >/dev/null 2>&1; then SVC_USER=salah; else SVC_USER=""; fi
fi
if [ -n "$SVC_USER" ]; then
  if command -v runuser >/dev/null 2>&1; then
    runuser -u "$SVC_USER" -- "$TMP/$NAME" -version >/dev/null || { echo "New file does not run, update skipped"; exit 1; }
  else
    su -s /bin/sh "$SVC_USER" -c '"$0" -version' "$TMP/$NAME" >/dev/null || { echo "New file does not run, update skipped"; exit 1; }
  fi
else
  "$TMP/$NAME" -version >/dev/null || { echo "New file does not run, update skipped"; exit 1; }
fi
install -m 755 "$TMP/$NAME" "$BIN.new" && mv -f "$BIN.new" "$BIN"
systemctl restart salah-screen
echo "Updated from $CURRENT to $LATEST"
