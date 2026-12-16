#!/usr/bin/env bash
# Installs the Salah Screen server on Raspberry Pi OS, Ubuntu or Debian.
# Usage: curl -fsSL https://raw.githubusercontent.com/samadfm/salah-screen/main/install/install-linux.sh | sudo bash
# Add --kiosk to also show the display full screen on this device at boot.
# Add --screen URL to only show a site from a central server, without installing a server here.
set -euo pipefail
REPO="${SALAH_REPO:-samadfm/salah-screen}"
[[ "$REPO" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]] || { echo "Invalid SALAH_REPO"; exit 1; }
[ "$(id -u)" -eq 0 ] || { echo "Please run with sudo"; exit 1; }
# setup_kiosk URL EXTRA_FLAGS: show URL full screen on this device at every boot.
setup_kiosk() {
  local KURL="$1" EXTRA="$2" KUSER PW_LINE KHOME BROWSER
  KUSER="${SUDO_USER:-}"
  if [ -z "$KUSER" ] || [ "$KUSER" = "root" ]; then
    if getent passwd pi >/dev/null 2>&1; then KUSER="pi"
    else echo "Skipping kiosk setup: run as sudo from your desktop user account so autologin knows which user to start." >&2; return 0
    fi
  fi
  PW_LINE="$(getent passwd "$KUSER" || true)"
  [ -n "$PW_LINE" ] || { echo "User $KUSER does not exist, skipping kiosk setup." >&2; return 0; }
  KHOME="$(printf '%s\n' "$PW_LINE" | cut -d: -f6)"
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -y
  apt-get install -y --no-install-recommends xserver-xorg xinit x11-xserver-utils openbox unclutter
  # Sound for the Adhan: Chromium needs an audio service, which server and Lite images do not have.
  apt-get install -y --no-install-recommends pipewire pipewire-pulse wireplumber alsa-utils || true
  systemctl --global enable pipewire.socket pipewire-pulse.socket wireplumber.service >/dev/null 2>&1 || true
  for c in Master Speaker PCM Headphone; do amixer -q sset "$c" 85% unmute >/dev/null 2>&1 || true; done
  alsactl store >/dev/null 2>&1 || true
  apt-get install -y chromium-browser || apt-get install -y chromium
  BROWSER="$(command -v chromium-browser || command -v chromium)"
  mkdir -p /etc/systemd/system/getty@tty1.service.d
  printf '[Service]\nExecStart=\nExecStart=-/sbin/agetty --autologin %s --noclear %%I $TERM\n' "$KUSER" > /etc/systemd/system/getty@tty1.service.d/autologin.conf
  grep -q salah-kiosk "$KHOME/.bash_profile" 2>/dev/null || cat >> "$KHOME/.bash_profile" <<'P'
# salah-kiosk: start the screen on the physical display only
if [ -z "${DISPLAY:-}" ] && [ "$(tty)" = "/dev/tty1" ]; then exec startx; fi
P
  cat > "$KHOME/.xinitrc" <<'X'
#!/bin/sh
xset s off; xset s noblank; xset -dpms
unclutter -idle 0.5 -root &
openbox &
while true; do
  "$SALAH_BROWSER" --kiosk $SALAH_EXTRA --noerrdialogs --disable-infobars --disable-session-crashed-bubble --no-first-run --autoplay-policy=no-user-gesture-required --check-for-update-interval=31536000 "$SALAH_URL"
  sleep 3
done
X
  sed -i "2i SALAH_BROWSER='$BROWSER'\nSALAH_URL='$KURL'\nSALAH_EXTRA='$EXTRA'" "$KHOME/.xinitrc"
  chmod 755 "$KHOME/.xinitrc"
  chown "$KUSER":"$KUSER" "$KHOME/.xinitrc" "$KHOME/.bash_profile"
  systemctl daemon-reload
  echo "Kiosk ready for user $KUSER. Reboot to start: sudo reboot"
}

# Screen only: no server here, show a site from a central Salah Screen server.
# Usage: curl -fsSL .../install-linux.sh | sudo bash -s -- --screen "http://SERVER:8080/display/?site=SITE"
SCREEN_URL=""
ARGS=("$@")
for i in "${!ARGS[@]}"; do
  if [ "${ARGS[$i]}" = "--screen" ]; then SCREEN_URL="${ARGS[$((i+1))]:-}"; fi
done
if [ -n "$SCREEN_URL" ]; then
  URL_RE='^https?://[][A-Za-z0-9._:/-]+([?]site=[a-z0-9][a-z0-9-]{0,39})?$'
  [[ "$SCREEN_URL" =~ $URL_RE ]] || { echo "Invalid screen URL. Example: http://192.168.1.20:8080/display/?site=masjid-al-noor" >&2; exit 1; }
  setup_kiosk "$SCREEN_URL" ""
  exit 0
fi

case "$(uname -m)" in
  x86_64) ARCH=amd64;; aarch64|arm64) ARCH=arm64;; armv7l|armv6l) ARCH=armv7;; *) echo "Unsupported CPU $(uname -m)"; exit 1;;
esac
SVC_USER=_salahscreen
URL="https://github.com/$REPO/releases/latest/download/salah-screen-linux-$ARCH"
echo "Downloading $URL"
mkdir -p /opt/salah-screen /var/lib/salah-screen
chmod 755 /opt/salah-screen
TMP=$(mktemp -d /opt/salah-screen/.install.XXXXXX); trap 'rm -rf "$TMP"' EXIT
curl -fsSL "$URL" -o "$TMP/salah-screen-linux-$ARCH"
curl -fsSL "https://github.com/$REPO/releases/latest/download/SHA256SUMS.txt" -o "$TMP/SHA256SUMS.txt"
(cd "$TMP" && grep -E "^[a-fA-F0-9]{64}  ?\\*?salah-screen-linux-$ARCH\$" SHA256SUMS.txt | sha256sum -c -) || { echo "Checksum check failed, stopping"; exit 1; }
install -m 755 "$TMP/salah-screen-linux-$ARCH" /opt/salah-screen/salah-screen
id "$SVC_USER" >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin "$SVC_USER"
chown -R "$SVC_USER":"$SVC_USER" /var/lib/salah-screen
chmod 750 /var/lib/salah-screen

cat > /etc/systemd/system/salah-screen.service <<'UNIT'
[Unit]
Description=Salah Screen prayer time display
After=network-online.target
Wants=network-online.target
[Service]
User=_salahscreen
Group=_salahscreen
ExecStart=/opt/salah-screen/salah-screen -data /var/lib/salah-screen -listen :8080
Restart=always
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/salah-screen
PrivateTmp=true
[Install]
WantedBy=multi-user.target
UNIT

# Automatic updates once a day (skip with --no-auto-update)
if [[ " $* " != *" --no-auto-update "* ]]; then
  cat > /opt/salah-screen/update.sh <<'UPD'
#!/usr/bin/env bash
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
UPD
  chmod 755 /opt/salah-screen/update.sh
  cat > /etc/systemd/system/salah-screen-update.service <<UNIT
[Unit]
Description=Update Salah Screen to the newest release
After=network-online.target
Wants=network-online.target
[Service]
Type=oneshot
Environment=SALAH_REPO=$REPO
ExecStart=/opt/salah-screen/update.sh
UNIT
  cat > /etc/systemd/system/salah-screen-update.timer <<'UNIT'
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
systemctl enable salah-screen
systemctl restart salah-screen
[ -f /etc/systemd/system/salah-screen-update.timer ] && systemctl enable --now salah-screen-update.timer
sleep 2
IP=$(hostname -I | awk '{print $1}')
echo
echo "Installed. Display: http://$IP:8080/display/   Admin: http://$IP:8080/admin/"
echo "Setup code for the first login: $(cat /var/lib/salah-screen/setup-code.txt 2>/dev/null || echo 'see: journalctl -u salah-screen')"

if [[ " $* " == *" --kiosk "* ]]; then
  setup_kiosk "http://localhost:8080/display/" "--incognito"
fi
