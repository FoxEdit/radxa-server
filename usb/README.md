# USB mass storage on Radxa

`install.sh` installs a udev rule, a systemd service template and a mount helper.
A USB block device with a detected filesystem is mounted read-write at the first
free path `/mnt/usb/USB1`, `/mnt/usb/USB2`, and so on (up to USB99). A filesystem
on a partition and one directly on the disk are both supported. Each filesystem
gets its own folder. Numbers are reused after removal and can change on reconnect.

The rule starts the service; it does not perform mounting inside udev. The service
is bound to the block device. When the device disappears, the service stops and
cleans up the mount point. If ordinary unmount fails because a file is in use, it
uses a lazy unmount so the slot can be released. It cannot preserve unwritten data
when a flash drive is unplugged during a write.

Install on Radxa as root:

```bash
./install.sh
```

Use the existing client from Ubuntu:

```bash
./bin/radxa-files --root /mnt/usb list
./bin/radxa-files --root /mnt/usb/USB1 list
./bin/radxa-files --root /mnt/usb/USB1 upload ./file.bin file.bin
```

Check device and service state on Radxa:

```bash
lsblk -o NAME,TRAN,FSTYPE,MOUNTPOINTS
findmnt -R /mnt/usb
systemctl status 'radxa-usb-mount@*.service'
journalctl -b -u 'radxa-usb-mount@*.service' --no-pager
```

No service needs to be enabled: udev starts an instance for each detected USB
filesystem. The helper checks `ID_BUS=usb` and `ID_FS_USAGE=filesystem` again before
mounting. Other storage, including the eMMC root disk, is ignored.
