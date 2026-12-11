#!/bin/bash
set -euo pipefail
base=/root/radxa-ap-autostart
apnet=/etc/systemd/network/05-radxa-files-ap.network
wifi=/etc/netplan/30-wifi.yaml
saved=/root/radxa-ap-autostart/30-wifi.yaml
case "${1:-}" in
arm)
 test ! -e "$base/armed"
 test -f "$wifi"
 for f in "$apnet" /etc/systemd/system/radxa-files-ap.service /etc/systemd/system/radxa-files-dhcp.service /etc/systemd/system/radxa-files-rollback.timer /etc/systemd/system/radxa-files-rollback.service; do test ! -e "$f"; done
 test -f /root/radxa-ap-test/hostapd.conf
 test -f /root/radxa-ap-test/dnsmasq.conf
 cp -p "$wifi" "$saved"
 cat > "$apnet" <<'UNIT'
[Match]
Name=wlan0
[Network]
Address=192.168.50.1/24
DHCP=no
LinkLocalAddressing=no
IPv6AcceptRA=no
ConfigureWithoutCarrier=yes
UNIT
 cat > /etc/systemd/system/radxa-files-ap.service <<'UNIT'
[Unit]
Description=Radxa Files 5 GHz Wi-Fi access point
After=systemd-networkd.service sys-subsystem-net-devices-wlan0.device
BindsTo=sys-subsystem-net-devices-wlan0.device
Wants=systemd-networkd.service
[Service]
Type=simple
ExecStart=/usr/sbin/hostapd /root/radxa-ap-test/hostapd.conf
Restart=on-failure
RestartSec=3
[Install]
WantedBy=multi-user.target
UNIT
 cat > /etc/systemd/system/radxa-files-dhcp.service <<'UNIT'
[Unit]
Description=Radxa Files access point DHCP
After=radxa-files-ap.service
Requires=radxa-files-ap.service
[Service]
Type=simple
ExecStart=/usr/sbin/dnsmasq --keep-in-foreground --conf-file=/root/radxa-ap-test/dnsmasq.conf
Restart=on-failure
RestartSec=3
[Install]
WantedBy=multi-user.target
UNIT
 cat > /etc/systemd/system/radxa-files-rollback.service <<'UNIT'
[Unit]
Description=Restore prior Radxa Wi-Fi after unconfirmed AP boot
[Service]
Type=oneshot
ExecStart=/bin/bash /root/radxa-ap-autostart/autostart.sh restore
UNIT
 cat > /etc/systemd/system/radxa-files-rollback.timer <<'UNIT'
[Unit]
Description=Radxa AP boot verification deadline
[Timer]
OnBootSec=5min
AccuracySec=1s
Unit=radxa-files-rollback.service
[Install]
WantedBy=timers.target
UNIT
 touch "$base/armed"
 mv "$wifi" "$base/30-wifi.yaml.disabled"
 netplan generate
 systemctl daemon-reload
 systemctl enable radxa-files-ap.service radxa-files-dhcp.service radxa-files-rollback.timer
 sync
 echo 'Armed. Reboot to test. Five-minute fallback to prior router.'
 ;;
confirm)
 test -e "$base/armed"
 systemctl is-active --quiet radxa-files-ap.service
 systemctl is-active --quiet radxa-files-dhcp.service
 systemctl stop radxa-files-rollback.timer
 systemctl disable radxa-files-rollback.timer
 mv "$base/armed" "$base/confirmed"
 sync
 echo 'AP autostart confirmed. Router Wi-Fi is no longer the default.'
 ;;
restore)
 exec >> "$base/restore.log" 2>&1
 date -Is
 test -e "$base/armed" || exit 0
 journalctl -b -u radxa-files-ap.service --no-pager > "$base/ap-boot.log" || true
 journalctl -b -u radxa-files-dhcp.service --no-pager > "$base/dhcp-boot.log" || true
 cp -p "$saved" "$wifi"
 rm -f "$apnet"
 netplan generate
 systemctl disable radxa-files-ap.service radxa-files-dhcp.service radxa-files-rollback.timer
 mv "$base/armed" "$base/rolled-back"
 sync
 systemctl --no-block reboot
 ;;
*) echo 'Usage: autostart.sh arm | confirm | restore' >&2; exit 2;;
esac
