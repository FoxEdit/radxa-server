#!/bin/sh
# Runtime-only test. A reboot restores the original firmware selection.
set -eu
base=/run/radxa-firmware-trial
case "${1:-}" in
prepare)
 test ! -e "$base"
 test -z "$(cat /sys/module/firmware_class/parameters/path)"
 mkdir -p "$base/brcm"
 chmod 700 "$base"
 basename "$(readlink -f /sys/class/net/wlan0/device)" > "$base/device"
 cp /sys/module/firmware_class/parameters/path "$base/old-path"
 cp /lib/firmware/cypress/cyfmac43455-sdio.bin "$base/brcm/brcmfmac43455-sdio.radxa,zero.bin"
 cp /lib/firmware/cypress/cyfmac43455-sdio.clm_blob "$base/brcm/brcmfmac43455-sdio.radxa,zero.clm_blob"
 cp /lib/firmware/cypress/cyfmac43455-sdio.clm_blob "$base/brcm/brcmfmac43455-sdio.clm_blob"
 cp /lib/firmware/brcm/brcmfmac43455-sdio.txt "$base/brcm/brcmfmac43455-sdio.radxa,zero.txt"
 ;;
apply|rollback)
 exec >> "$base/events.log" 2>&1
 date
 device=$(cat "$base/device")
 systemctl stop netplan-wpa-wlan0.service
 if [ "${1}" = apply ]; then
  printf '%s\n' "$base" > /sys/module/firmware_class/parameters/path
 else
  cat "$base/old-path" > /sys/module/firmware_class/parameters/path
 fi
 if [ -L "/sys/bus/sdio/drivers/brcmfmac/$device" ]; then
  printf '%s' "$device" > /sys/bus/sdio/drivers/brcmfmac/unbind
 fi
 printf '%s' "$device" > /sys/bus/sdio/drivers/brcmfmac/bind
 for i in $(seq 1 20); do
  [ ! -e /sys/class/net/wlan0 ] || break
  sleep 1
 done
 iw reg set RU
 systemctl start netplan-wpa-wlan0.service
 networkctl reconfigure wlan0
 date
 ;;
*) exit 2;;
esac
