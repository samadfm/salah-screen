#!/usr/bin/env bash
# Salah Screen automatic updater for Linux and Raspberry Pi.
# Runs once a day from salah-screen-update.timer. It downloads the newest release,
# checks its SHA256 checksum, swaps the program and restarts the service.
set -euo pipefail
REPO="${SALAH_REPO:-samadfm/salah-screen}"
BIN=/opt/salah-screen/salah-screen
case "$(uname -m)" in
  x86_64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; armv7l|armv6l) ARCH=armv7;; *) exit 0;;
esac
JSON=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest") || { echo "Could not reach GitHub"; exit 0; }
LATEST=$(printf '%s\n' "$JSON" | grep -o '"tag_name": *"[^"]*"' | head -n1 | cut -d'"' -f4 || true)
CURRENT=$("$BIN" -version 2>/dev/null | awk '{print $NF}')
[ -n "$LATEST" ] || { echo "Could not read the latest version"; exit 0; }
if [ "$LATEST" = "$CURRENT" ]; then echo "Up to date ($CURRENT)"; exit 0; fi
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
NAME="salah-screen-linux-$ARCH"
curl -fsSL "https://github.com/$REPO/releases/download/$LATEST/$NAME" -o "$TMP/$NAME"
curl -fsSL "https://github.com/$REPO/releases/download/$LATEST/SHA256SUMS.txt" -o "$TMP/SHA256SUMS.txt"
(cd "$TMP" && grep " $NAME\$" SHA256SUMS.txt | sha256sum -c -) || { echo "Checksum failed, update skipped"; exit 1; }
chmod 755 "$TMP/$NAME"
"$TMP/$NAME" -version >/dev/null || { echo "New file does not run, update skipped"; exit 1; }
install -m 755 "$TMP/$NAME" "$BIN.new" && mv -f "$BIN.new" "$BIN"
systemctl restart salah-screen
echo "Updated from $CURRENT to $LATEST"
