#!/bin/bash
# Turns a fresh Raspberry Pi OS Lite (64-bit) into GigPrompt.
# Run on the Pi from the gigprompt-setup folder:
#   sudo bash /boot/firmware/gigprompt-setup/install.sh
# Safe to run again, e.g. to update the binary (turn READ_ONLY off first, see
# REPAIR.md).
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=setup.conf
. "$HERE/setup.conf"

if [[ $EUID -ne 0 ]]; then
	echo "Run with sudo." >&2
	exit 1
fi
if [[ ${#WIFI_PASSWORD} -lt 8 || "$WIFI_PASSWORD" == "change-me-please" ]]; then
	echo "Set WIFI_PASSWORD (8+ characters) in setup.conf first." >&2
	exit 1
fi

step() { echo; echo "==> $*"; }

if [[ "$(findmnt -no FSTYPE /)" == "overlay" ]]; then
	echo "The system is read-only (overlay). Disable it first: sudo raspi-config nonint do_overlayfs 1 && sudo reboot" >&2
	exit 1
fi

step "Packages"
apt-get update
apt-get install -y --no-install-recommends poppler-utils cage avahi-daemon fonts-dejavu-core
apt-get install -y --no-install-recommends chromium || apt-get install -y --no-install-recommends chromium-browser
CHROMIUM="$(command -v chromium || command -v chromium-browser)"

step "Users"
id gigprompt &>/dev/null || useradd --system --home /nonexistent --shell /usr/sbin/nologin gigprompt
# input: footswitch; video: vcgencmd; systemd-journal: logs in the diagnostics.
usermod -aG input,video,systemd-journal gigprompt
id kiosk &>/dev/null || useradd --create-home --shell /usr/sbin/nologin kiosk
usermod -aG video,render,input kiosk

step "GigPrompt binary"
install -D -m 0755 "$HERE/gigprompt" /opt/gigprompt/gigprompt
install -m 0644 "$HERE/VERSION" /opt/gigprompt/VERSION 2>/dev/null || true

step "Data stick (label GIGPROMPT) at /data"
mkdir -p /data
if ! grep -q 'LABEL=GIGPROMPT' /etc/fstab; then
	echo 'LABEL=GIGPROMPT /data ext4 defaults,noatime,nofail,x-systemd.device-timeout=10s 0 2' >>/etc/fstab
fi
systemctl daemon-reload
mount /data 2>/dev/null || echo "   No GIGPROMPT stick found yet; using /data on the SD card for now."
mkdir -p /data/journal
chown gigprompt:gigprompt /data

step "Persistent journal on the data stick"
install -m 0644 "$HERE/var-log-journal.mount" /etc/systemd/system/var-log-journal.mount
install -D -m 0644 "$HERE/journald.conf" /etc/systemd/journald.conf.d/gigprompt.conf
install -D -m 0644 "$HERE/journal-flush.conf" /etc/systemd/system/systemd-journal-flush.service.d/gigprompt.conf

step "Services"
install -m 0644 "$HERE/gigprompt.service" /etc/systemd/system/gigprompt.service
sed "s#@CHROMIUM@#$CHROMIUM#" "$HERE/gigprompt-kiosk.service" >/etc/systemd/system/gigprompt-kiosk.service
systemctl daemon-reload
systemctl enable var-log-journal.mount gigprompt.service gigprompt-kiosk.service avahi-daemon.service
systemctl disable getty@tty1.service 2>/dev/null || true

step "Hostname $HOSTNAME"
hostnamectl set-hostname "$HOSTNAME"
sed -i "s/^127\.0\.1\.1.*/127.0.1.1\t$HOSTNAME/" /etc/hosts

step "Wi-Fi access point \"$WIFI_SSID\""
raspi-config nonint do_wifi_country "$WIFI_COUNTRY"
nmcli connection delete gigprompt-ap &>/dev/null || true
nmcli connection add type wifi ifname wlan0 con-name gigprompt-ap autoconnect yes \
	ssid "$WIFI_SSID" 802-11-wireless.mode ap 802-11-wireless.band bg \
	ipv4.method shared ipv4.addresses 10.42.0.1/24 ipv6.method disabled \
	wifi-sec.key-mgmt wpa-psk wifi-sec.psk "$WIFI_PASSWORD" \
	connection.autoconnect-priority 100
# Also reachable as http://gigprompt.lan. No catch-all DNS: that makes phones
# show captive-portal popups and drop the network.
mkdir -p /etc/NetworkManager/dnsmasq-shared.d
echo "address=/$HOSTNAME.lan/10.42.0.1" >/etc/NetworkManager/dnsmasq-shared.d/gigprompt.conf
# Wi-Fi power saving causes laggy page turns from phones.
printf '[connection]\nwifi.powersave = 2\n' >/etc/NetworkManager/conf.d/gigprompt-powersave.conf

step "Screen: never blank, rotation $SCREEN_ROTATE"
CMDLINE=/boot/firmware/cmdline.txt
grep -q 'consoleblank=0' "$CMDLINE" || sed -i 's/$/ consoleblank=0/' "$CMDLINE"
sed -i 's/ video=HDMI-A-1:[^ ]*//' "$CMDLINE"
if [[ "$SCREEN_ROTATE" == "180" ]]; then
	sed -i 's/$/ video=HDMI-A-1:rotate=180/' "$CMDLINE"
fi

if [[ "$READ_ONLY" == "1" ]]; then
	step "Read-only system (overlay file system)"
	raspi-config nonint do_overlayfs 0
fi

step "Done. Reboot with: sudo reboot"
echo "Then join Wi-Fi \"$WIFI_SSID\" and open http://$HOSTNAME.local or http://10.42.0.1"
