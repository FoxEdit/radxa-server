#!/bin/bash
set -euo pipefail
base=/root/radxa-ap-test
net=/run/systemd/network/05-radxa-ap-test.network
case "${1:-}" in
start)
 test ! -e "$net"
 systemd-run --unit=radxa-ap-rollback --on-active=5min /bin/bash "$base/trial.sh" restore
 systemctl is-active --quiet radxa-ap-rollback.timer
 trap 'bash "$base/trial.sh" restore' ERR
 cat > "$net" <<'NET'
[Match]
Name=wlan0
[Network]
Address=192.168.50.1/24
DHCP=no
LinkLocalAddressing=no
IPv6AcceptRA=no
ConfigureWithoutCarrier=yes
NET
 systemctl stop netplan-wpa-wlan0.service
 networkctl reload
 networkctl reconfigure wlan0
 systemd-run --unit=radxa-ap-hostapd /usr/sbin/hostapd "$base/hostapd.conf"
 systemd-run --unit=radxa-ap-dhcp /usr/sbin/dnsmasq --keep-in-foreground --conf-file="$base/dnsmasq.conf"
 sleep 3
 systemctl is-active --quiet radxa-ap-hostapd.service radxa-ap-dhcp.service
 iw dev wlan0 info > "$base/ap-interface.log"
 ;;
restore)
 exec >> "$base/restore.log" 2>&1
 date -Is
 journalctl -u radxa-ap-hostapd.service --no-pager > "$base/hostapd.log" || true
 systemctl stop radxa-ap-hostapd.service radxa-ap-dhcp.service || true
 rm -f "$net"
 ip address del 192.168.50.1/24 dev wlan0 2>/dev/null || true
 networkctl reload
 systemctl start netplan-wpa-wlan0.service
 networkctl reconfigure wlan0
 systemctl stop radxa-ap-rollback.timer || true
 ;;
keep)
 systemctl stop radxa-ap-rollback.timer
 if systemctl is-active --quiet radxa-ap-rollback.service; then
  echo 'Rollback already running' >&2; exit 1
 fi
 echo 'AP stays active until reboot or trial.sh restore; boot configuration unchanged.'
 ;;
*) echo 'Usage: trial.sh start | keep | restore' >&2; exit 2;;
esac
