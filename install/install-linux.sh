#!/usr/bin/env bash
# Installs the Salah Screen server on Raspberry Pi OS, Ubuntu or Debian.
# Usage: curl -fsSL https://raw.githubusercontent.com/samadfm/salah-screen/main/install/install-linux.sh | sudo bash
# Add --kiosk to also show the display full screen on this device at boot.
set -euo pipefail
REPO="${SALAH_REPO:-samadfm/salah-screen}"
[ "$(id -u)" -eq 0 ] || { echo "Please run with sudo"; exit 1; }
case "$(uname -m)" in
  x86_64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; armv7l|armv6l) ARCH=armv7;; *) echo "Unsupported CPU $(uname -m)"; exit 1;;
esac
URL="https://github.com/$REPO/releases/latest/download/salah-screen-linux-$ARCH"
echo "Downloading $URL"
mkdir -p /opt/salah-screen /var/lib/salah-screen
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
curl -fsSL "$URL" -o "$TMP/salah-screen-linux-$ARCH"
curl -fsSL "https://github.com/$REPO/releases/latest/download/SHA256SUMS.txt" -o "$TMP/SHA256SUMS.txt"
(cd "$TMP" && grep " salah-screen-linux-$ARCH\$" SHA256SUMS.txt | sha256sum -c -) || { echo "Checksum check failed, stopping"; exit 1; }
install -m 755 "$TMP/salah-screen-linux-$ARCH" /opt/salah-screen/salah-screen
id salah >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin salah
chown -R salah:salah /var/lib/salah-screen
curl -fsSL "https://raw.githubusercontent.com/$REPO/main/install/salah-screen.service" -o /etc/systemd/system/salah-screen.service
# Automatic updates once a day (skip with --no-auto-update)
if [[ " $* " != *" --no-auto-update "* ]]; then
  curl -fsSL "https://raw.githubusercontent.com/$REPO/main/install/update-linux.sh" -o /opt/salah-screen/update.sh
  chmod 755 /opt/salah-screen/update.sh
  cat > /etc/systemd/system/salah-screen-update.service <<UNIT
[Unit]
Description=Update Salah Screen to the newest release
After=network-online.target
[Service]
Type=oneshot
Environment=SALAH_REPO=$REPO
ExecStart=/opt/salah-screen/update.sh
UNIT
  cat > /etc/systemd/system/salah-screen-update.timer <<UNIT
[Unit]
Description=Daily Salah Screen update check
[Timer]
OnCalendar=*-*-* 04:20
RandomizedDelaySec=45m
Persistent=true
[Install]
WantedBy=timers.target
UNIT
fi
systemctl daemon-reload
systemctl enable --now salah-screen
[ -f /etc/systemd/system/salah-screen-update.timer ] && systemctl enable --now salah-screen-update.timer
sleep 2
IP=$(hostname -I | awk '{print $1}')
echo
echo "Installed. Display: http://$IP:8080/display/   Admin: http://$IP:8080/admin/"
echo "Setup code for the first login: $(cat /var/lib/salah-screen/setup-code.txt 2>/dev/null || echo 'see: journalctl -u salah-screen')"
if [[ " $* " == *" --kiosk "* ]]; then
  curl -fsSL "https://raw.githubusercontent.com/$REPO/main/install/kiosk-linux.sh" | bash -s -- "${SUDO_USER:-pi}"
fi
