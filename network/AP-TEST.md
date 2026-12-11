# Radxa 5 GHz AP test

Firmware boot trial succeeded with Cypress 7.45.234. Board-specific overrides in
/lib/firmware/brcm enable channels 36–48; original generic firmware remains intact.
The firmware rollback timer is disabled after successful verification.

AP configuration: /root/radxa-ap-test on Radxa. SSID Radxa-Files-5G, WPA2-CCMP,
RU, channel 36, requested 80 MHz width. Verified after startup: channel 36, 5180 MHz, width 80 MHz.
Password is stored in hostapd.conf (root-only) and locally in ap-credentials.json.
Hostapd and dnsmasq-base were installed; stock hostapd service is masked.

This is a runtime test: the network override lives under /run, hostapd/DHCP run in
transient systemd units. The original Netplan connection is unchanged. Clients get
192.168.50.10–50, with Radxa at 192.168.50.1. DHCP does not advertise a default route
or DNS, allowing the Ubuntu PC to retain internet through its Ethernet connection.

The start script arms a five-minute rollback before disconnecting from the router.
After validating AP/SSH, trial.sh keep cancels rollback. The AP then lasts until
reboot or manual restore. AP autostart is not configured yet.

Via authenticated SSH on Radxa:

    bash /root/radxa-ap-test/trial.sh keep
    bash /root/radxa-ap-test/trial.sh restore

`restore` stops the AP/DHCP, removes the runtime network override and resumes the
original Netplan Wi-Fi client. That operation disconnects AP clients. Reboot also
returns to the original router connection, retaining the working newer firmware.

Logs: journalctl -u radxa-ap-hostapd.service; journalctl -u radxa-ap-start.service.
On rollback a hostapd log snapshot is saved in /root/radxa-ap-test/hostapd.log.

AP verified over SSH at 192.168.50.1; Ubuntu received 192.168.50.21.
The five-minute AP rollback was cancelled with trial.sh keep.
The new IP was added to known_hosts using the host public key retrieved over
SSH authenticated against the previously trusted 192.168.1.92 identity.
