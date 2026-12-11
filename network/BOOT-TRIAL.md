# Boot firmware trial (staged, not armed)

Target: root@192.168.1.92. Region stays RU. Original generic firmware and network
configuration are left intact. Script on Radxa: /root/radxa-wifi-boot-trial/trial.sh.
Network configuration backup: /root/radxa-wifi-boot-trial/netplan-backup (private).

`arm` creates two previously absent board-specific firmware overrides using the
already installed Cypress pair and enables a timer for the NEXT boot. It does not
reboot. After reboot, `keep` must be run within four minutes, after verifying SSH,
firmware version and channel availability. Otherwise the board saves kernel/Wi-Fi
logs in /root/radxa-wifi-boot-trial, removes the two overrides and reboots once to
restore the original selection. The timer cannot recover a kernel hang.

Offline recovery if Linux cannot reach the timer: mount the Radxa root filesystem
on another machine, remove ONLY these two trial-created files beneath that mount:

- lib/firmware/brcm/brcmfmac43455-sdio.radxa,zero.bin
- lib/firmware/brcm/brcmfmac43455-sdio.radxa,zero.clm_blob

Also remove root/radxa-wifi-boot-trial/armed and the symlink
etc/systemd/system/timers.target.wants/radxa-wifi-boot-rollback.timer beneath that
mount, then safely unmount before booting Radxa. Keep the generic firmware files.

The prior runtime experiment lost SSH after driver rebind. Reboot recovered access;
its trial logs did not survive, so the cause is unconfirmed. Do not repeat live
unbind/rebind as a recovery mechanism.
