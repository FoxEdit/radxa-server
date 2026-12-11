#!/bin/bash
set -euo pipefail

if (( EUID != 0 )); then
    echo 'Run as root on Radxa' >&2
    exit 1
fi

cd "$(dirname "$0")"
install -D -m 0755 radxa-usb-mount /usr/local/libexec/radxa-usb-mount
install -D -m 0644 radxa-usb-mount@.service /etc/systemd/system/radxa-usb-mount@.service
install -D -m 0644 90-radxa-usb-mount.rules /etc/udev/rules.d/90-radxa-usb-mount.rules
install -d -m 0755 /mnt/usb
systemctl daemon-reload
udevadm control --reload-rules

echo 'USB automount installed. Plug in a USB storage device to test it.'
