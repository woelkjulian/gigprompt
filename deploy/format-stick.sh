#!/bin/bash
# Formats a USB stick as the GigPrompt data stick (ext4, label GIGPROMPT).
# ERASES THE STICK. Run on the Pi: sudo bash format-stick.sh /dev/sda
set -euo pipefail

DEV="${1:-}"
if [[ $EUID -ne 0 || -z "$DEV" ]]; then
	echo "Usage: sudo bash $0 /dev/sdX   (see lsblk for the stick's name)" >&2
	exit 1
fi
if [[ ! -b "$DEV" || "$(lsblk -ndo TRAN "$DEV")" != "usb" ]]; then
	echo "$DEV is not a USB disk. Refusing." >&2
	lsblk -o NAME,SIZE,TRAN,MODEL,MOUNTPOINTS
	exit 1
fi

lsblk -o NAME,SIZE,MODEL,MOUNTPOINTS "$DEV"
read -r -p "Erase everything on $DEV? Type YES: " answer
[[ "$answer" == "YES" ]] || exit 1

umount "$DEV"* 2>/dev/null || true
parted -s "$DEV" mklabel gpt mkpart gigprompt ext4 1MiB 100%
sleep 1
PART="$(lsblk -nlpo NAME "$DEV" | sed -n 2p)"
mkfs.ext4 -F -L GIGPROMPT "$PART"
echo "Done. Plug it into the Pi and reboot (or: sudo mount /data)."
