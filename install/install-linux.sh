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
curl -fsSL "$URL" -o /opt/salah-screen/salah-screen
chmod 755 /opt/salah-screen/salah-screen
id salah >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin salah
chown -R salah:salah /var/lib/salah-screen
curl -fsSL "https://raw.githubusercontent.com/$REPO/main/install/salah-screen.service" -o /etc/systemd/system/salah-screen.service
systemctl daemon-reload
systemctl enable --now salah-screen
sleep 2
IP=$(hostname -I | awk '{print $1}')
echo
echo "Installed. Display: http://$IP:8080/display/   Admin: http://$IP:8080/admin/"
echo "Setup code for the first login: $(cat /var/lib/salah-screen/setup-code.txt 2>/dev/null || echo 'see: journalctl -u salah-screen')"
if [ "${1:-}" = "--kiosk" ]; then
  curl -fsSL "https://raw.githubusercontent.com/$REPO/main/install/kiosk-linux.sh" | bash -s -- "${SUDO_USER:-pi}"
fi
