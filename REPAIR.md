# GigPrompt — quick repair sheet

Keep a printout of this sheet in the monitor box.

**Wi-Fi:** `GigPrompt` · password: ____________________
**Open:** http://gigprompt.local or **http://10.42.0.1**

The box holds three parts: the **Pi**, its **SD card** (the system) and the **USB stick labelled GIGPROMPT** (all songs and settings). Any one of them can be swapped on its own.

## During a show

| Problem | Do this |
|---|---|
| Footswitch does nothing | On a phone, open the Show tab, or tap ⏯ on the lyrics view. Both have big ◀ ▶ buttons. Check the USB cable afterwards; re-plugging it works without a restart. |
| Screen shows "Reconnecting…" or freezes | Wait 10 s. If nothing changes, pull the power, wait 5 s and plug it back in. It comes back on the same song. |
| Text too small or too big | Use A− / A+ in the phone's Show tab. |
| Wrong song order | Go to the Sets tab and drag the ≡ handle. The screen keeps showing the current song. |

## After a problem: get the logs

1. Join the Wi-Fi and open the address above.
2. Go to **More → Status, diagnostics & backup → Download diagnostics**.
3. Send the zip file to whoever fixes things. It contains no songs.

On the same page, red/yellow dots point at the problem. "Power" means the power supply is too weak: use the official Pi power supply.

## Swap the SD card (Pi won't boot, or acts strangely)

1. Pull the power.
2. Swap in a spare card from the box.
3. Power on. The songs are on the stick, so nothing is lost.

## Swap the Pi

1. Pull the power.
2. Move the **SD card**, the **USB stick**, the screen and the footswitch to the spare Pi.
3. Power on.

## The stick is broken or lost

1. Format a new stick on the Pi: `sudo bash /boot/firmware/gigprompt-setup/format-stick.sh /dev/sda`
2. Plug it in and reboot.
3. Open **Status → Restore backup…** and choose the latest backup zip.

**Make a backup after every change to the songs:** Status → Download backup. Keep it on a phone or in the cloud.

## Updating the software (at home, not before a gig)

The system is read-only, so changes only stick after switching that off:

```
sudo raspi-config nonint do_overlayfs 1 && sudo reboot
# copy the new gigprompt-setup folder to /boot/firmware/, then:
sudo bash /boot/firmware/gigprompt-setup/install.sh && sudo reboot
```

`install.sh` switches read-only mode back on by itself. Afterwards, update the spare cards too: the status page shows each card's version.
