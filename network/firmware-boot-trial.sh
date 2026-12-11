#!/bin/bash
# Staged boot test; no action without an explicit subcommand.
set -euo pipefail
base=/root/radxa-wifi-boot-trial
fw=/lib/firmware/brcm
unit=radxa-wifi-boot-rollback
names=(brcmfmac43455-sdio.radxa,zero.bin brcmfmac43455-sdio.radxa,zero.clm_blob)
case "${1:-}" in
arm)
 test ! -e "$base/armed"
 for name in "${names[@]}"; do test ! -e "$fw/$name"; test ! -L "$fw/$name"; done
 test ! -e /etc/systemd/system/$unit.service
 test ! -e /etc/systemd/system/$unit.timer
 cat > /etc/systemd/system/$unit.service <<'UNIT'
[Unit]
Description=Restore original Radxa Wi-Fi firmware after an unconfirmed boot test
[Service]
Type=oneshot
ExecStart=/bin/bash /root/radxa-wifi-boot-trial/trial.sh rollback
UNIT
 cat > /etc/systemd/system/$unit.timer <<'UNIT'
[Unit]
Description=Radxa Wi-Fi boot trial rollback deadline
[Timer]
OnBootSec=4min
AccuracySec=1s
Unit=radxa-wifi-boot-rollback.service
[Install]
WantedBy=timers.target
UNIT
 # Record ownership before creating overrides, allowing recovery after partial setup.
 touch "$base/armed"
 systemctl daemon-reload
 systemctl enable "$unit.timer"
 # Do not start the timer in this boot. It starts on the next boot.
 install -m 644 /lib/firmware/cypress/cyfmac43455-sdio.bin "$fw/${names[0]}"
 install -m 644 /lib/firmware/cypress/cyfmac43455-sdio.clm_blob "$fw/${names[1]}"
 sha256sum "$fw/${names[0]}" "$fw/${names[1]}" > "$base/installed.sha256"
 sync
 echo 'Armed. Next boot has a four-minute confirmation window.'
 ;;
rollback)
 exec >> "$base/rollback.log" 2>&1
 date -Is
 test -e "$base/armed" || exit 0
 journalctl -b --no-pager -k > "$base/trial-kernel.log" || true
 journalctl -b --no-pager -u netplan-wpa-wlan0.service > "$base/trial-wifi.log" || true
 # Only files absent before this trial are removed.
 for name in "${names[@]}"; do rm -f -- "$fw/$name"; done
 rm -f "$base/armed"
 systemctl disable "$unit.timer"
 sync
 systemctl --no-block reboot
 ;;
keep)
 test -e "$base/armed"
 systemctl stop "$unit.timer"
 systemctl is-active --quiet "$unit.service" && { echo 'Rollback is running; cannot confirm'; exit 1; }
 systemctl disable "$unit.timer"
 mv "$base/armed" "$base/confirmed"
 journalctl -b --no-pager -k > "$base/trial-kernel.log"
 sync
 echo 'Firmware trial confirmed; overrides retained.'
 ;;
*) echo 'Usage: trial.sh arm | keep | rollback' >&2; exit 2;;
esac
