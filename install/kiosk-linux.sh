#!/usr/bin/env bash
# Shows the display full screen at boot on Raspberry Pi OS, Ubuntu or Debian.
# Usage: sudo bash kiosk-linux.sh <user> [display URL]
set -euo pipefail
KUSER="${1:-${SUDO_USER:-}}"
URL="${2:-http://localhost:8080/display/}"
[ "$(id -u)" -eq 0 ] || { echo "Please run with sudo"; exit 1; }
if [ -z "$KUSER" ] || [ "$KUSER" = "root" ]; then
  if getent passwd pi >/dev/null 2>&1; then KUSER="pi"
  else echo "Pass the desktop username to run the kiosk, for example: sudo bash kiosk-linux.sh <username>" >&2; exit 1
  fi
fi
[[ "$KUSER" =~ ^[a-z_][a-z0-9_-]*$ ]] || { echo "Invalid username: $KUSER" >&2; exit 1; }
PW_LINE="$(getent passwd "$KUSER" || true)"
[ -n "$PW_LINE" ] || { echo "User $KUSER does not exist. Pass an existing username, for example: sudo bash kiosk-linux.sh <username>" >&2; exit 1; }
KHOME="$(printf '%s\n' "$PW_LINE" | cut -d: -f6)"
URL_RE='^https?://[][A-Za-z0-9._:/-]+([?]site=[a-z0-9][a-z0-9-]{0,39})?$'
[[ "$URL" =~ $URL_RE ]] || { echo "Invalid display URL: $URL" >&2; exit 1; }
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
  "$SALAH_BROWSER" --kiosk --incognito --noerrdialogs --disable-infobars --no-first-run --autoplay-policy=no-user-gesture-required --check-for-update-interval=31536000 "$SALAH_URL"
  sleep 3
done
X
sed -i "2i SALAH_BROWSER='$BROWSER'\nSALAH_URL='$URL'" "$KHOME/.xinitrc"
chmod 755 "$KHOME/.xinitrc"
chown "$KUSER":"$KUSER" "$KHOME/.xinitrc" "$KHOME/.bash_profile"
systemctl daemon-reload
echo "Kiosk ready for user $KUSER. Reboot to start: sudo reboot"
