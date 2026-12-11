#!/usr/bin/env python3
"""Repeatable Wi-Fi, HTTP storage, and direct disk measurements for Radxa Files."""

import argparse
import csv
import json
import shlex
import subprocess
import tempfile
import urllib.parse
import uuid
from pathlib import Path

SNAPSHOT = r"""
import json, os, sys, time
cpu = list(map(int, open('/proc/stat').readline().split()[1:]))
pid = int(sys.argv[1])
stat = open(f'/proc/{pid}/stat').read().split(') ', 1)[1].split()
disks = {}
for line in open('/proc/diskstats'):
    fields = line.split()
    if fields[2] in ('sda', 'mmcblk1'):
        disks[fields[2]] = [int(fields[5]), int(fields[9])]
print(json.dumps({'time': time.time(), 'cpu_total': sum(cpu),
                  'cpu_idle': cpu[3] + cpu[4],
                  'proc_ticks': int(stat[11]) + int(stat[12]),
                  'hz': os.sysconf('SC_CLK_TCK'), 'disks': disks}))
"""


def run(args, *, check=True):
    result = subprocess.run(args, text=True, capture_output=True)
    if check and result.returncode:
        raise RuntimeError(f"{shlex.join(args)}: {result.stderr.strip() or result.stdout.strip()}")
    return result


def ssh(args, command):
    return run(["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=7",
                "-F", "/dev/null", "-i", str(args.ssh_key),
                f"root@{args.host}", command]).stdout.strip()


def curl(url, *, upload=None, method=None, max_time=240):
    command = ["curl", "--noproxy", "*", "--http1.1", "--max-time", str(max_time),
               "-sS", "-o", "/dev/null",
               "-w", "%{http_code} %{time_total} %{size_upload} %{size_download}"]
    if method:
        command += ["-X", method]
    if upload:
        command += ["--data-binary", f"@{upload}"]
    result = run(command + [url]).stdout.strip().split()
    if len(result) != 4:
        raise RuntimeError(f"unexpected curl output: {result}")
    return int(result[0]), float(result[1]), int(float(result[2])), int(float(result[3]))


def snapshot(args, pid):
    command = "python3 -c " + shlex.quote(SNAPSHOT) + " " + str(pid)
    return json.loads(ssh(args, command))


def cpu_and_io(before, after, seconds):
    ticks = after["proc_ticks"] - before["proc_ticks"]
    proc_cpu = 100 * ticks / before["hz"] / seconds
    total = after["cpu_total"] - before["cpu_total"]
    idle = after["cpu_idle"] - before["cpu_idle"]
    host_busy = 100 * (total - idle) / total if total else 0
    disk = {}
    for name, old in before["disks"].items():
        if name in after["disks"]:
            new = after["disks"][name]
            disk[name] = [round((new[0] - old[0]) * 512 / 1048576, 2),
                          round((new[1] - old[1]) * 512 / 1048576, 2)]
    return round(proc_cpu, 1), round(host_busy, 1), json.dumps(disk, separators=(",", ":"))


def file_url(base, volume, name):
    query = urllib.parse.urlencode({"volume": volume, "path": name})
    return f"{base}/api/v1/content?{query}"


def drop_file_cache(args, path):
    code = "import os,sys; f=os.open(sys.argv[1],os.O_RDONLY); os.posix_fadvise(f,0,0,os.POSIX_FADV_DONTNEED); os.close(f)"
    ssh(args, "python3 -c " + shlex.quote(code) + " " + shlex.quote(path))


def add_row(writer, handle, **row):
    writer.writerow(row)
    handle.flush()
    print(f"{row['kind']:7} {row['volume']:8} {row['direction']:8} "
          f"{row['mib']:3} MiB  #{row['repeat']}  "
          f"{float(row['mib_s']):6.2f} MiB/s  {float(row['seconds']):6.2f} s", flush=True)


def measured_http(args, writer, handle, *, kind, volume, direction, mib,
                  repeat, url, pid, upload=None, expected=200):
    before = snapshot(args, pid)
    status, seconds, sent, received = curl(url, upload=upload,
                                           method="PUT" if upload else None)
    after = snapshot(args, pid)
    if status != expected:
        raise RuntimeError(f"HTTP {status} for {url}; expected {expected}")
    transferred = sent if upload else received
    if transferred != mib * 1048576:
        raise RuntimeError(f"transferred {transferred}, expected {mib * 1048576}")
    proc_cpu, host_busy, disk = cpu_and_io(before, after, seconds)
    add_row(writer, handle, kind=kind, volume=volume, direction=direction,
            mib=mib, repeat=repeat, seconds=round(seconds, 4),
            mib_s=round(mib / seconds, 3), proc_cpu_pct=proc_cpu,
            host_busy_pct=host_busy, disk_mib=disk)


def measured_disk(args, writer, handle, *, volume, root, direction, mib,
                  repeat, tag):
    path = f"{root}/.radxa-bench-{tag}-{mib}-{repeat}.bin"
    if direction == "write":
        dd = ["dd", "if=/dev/zero", f"of={path}", "bs=1M",
              f"count={mib}", "oflag=direct", "conv=fsync", "status=none"]
    else:
        dd = ["dd", f"if={path}", "of=/dev/null", "bs=1M",
              "iflag=direct", "status=none"]
    code = """import json,resource,subprocess,sys,time
command=json.loads(sys.argv[1])
before=resource.getrusage(resource.RUSAGE_CHILDREN)
started=time.monotonic()
subprocess.run(command,check=True)
seconds=time.monotonic()-started
after=resource.getrusage(resource.RUSAGE_CHILDREN)
print(json.dumps([seconds,after.ru_utime-before.ru_utime,after.ru_stime-before.ru_stime]))
"""
    seconds, user, system = json.loads(ssh(args, "python3 -c " + shlex.quote(code)
                                            + " " + shlex.quote(json.dumps(dd))))
    add_row(writer, handle, kind="disk", volume=volume, direction=direction,
            mib=mib, repeat=repeat, seconds=round(seconds, 4),
            mib_s=round(mib / seconds, 3),
            proc_cpu_pct=round(100 * (user + system) / seconds, 1),
            host_busy_pct="", disk_mib="")
    return path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="192.168.50.1")
    parser.add_argument("--ssh-key", type=Path,
                        default=Path.home() / ".ssh/radxa_ed25519")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--repeats", type=int, default=3)
    args = parser.parse_args()
    if args.repeats < 1:
        parser.error("--repeats must be positive")
    base = f"http://{args.host}"
    net = f"{base}:8081"
    tag = uuid.uuid4().hex[:10]
    args.output.parent.mkdir(parents=True, exist_ok=True)
    assert curl(net + "/healthz")[0] == 204
    volumes = json.loads(run(["curl", "--noproxy", "*", "-fsS",
                              base + "/api/v1/volumes"]).stdout)
    available = {volume["id"] for volume in volumes}
    if not {"internal", "USB1"}.issubset(available):
        raise RuntimeError(f"expected internal and USB1, got {available}")
    web_pid = int(ssh(args, "systemctl show -p MainPID --value radxa-files-web.service"))
    net_pid = int(ssh(args, "systemctl show -p MainPID --value radxa-files-netbench.service"))
    fields = ["kind", "volume", "direction", "mib", "repeat", "seconds",
              "mib_s", "proc_cpu_pct", "host_busy_pct", "disk_mib"]
    with tempfile.TemporaryDirectory(prefix="radxa-bench-") as tmpdir:
        files = {}
        for mib in (16, 64, 128):
            path = Path(tmpdir) / f"input-{mib}mib.bin"
            with path.open("wb") as file:
                file.truncate(mib * 1048576)
            files[mib] = path
        with args.output.open("w", newline="") as handle:
            writer = csv.DictWriter(handle, fieldnames=fields)
            writer.writeheader()
            for mib in (16, 64, 128):
                for repeat in range(1, args.repeats + 1):
                    measured_http(args, writer, handle, kind="network", volume="RAM",
                                  direction="upload", mib=mib, repeat=repeat,
                                  url=net + "/upload", pid=net_pid,
                                  upload=files[mib], expected=204)
                    measured_http(args, writer, handle, kind="network", volume="RAM",
                                  direction="download", mib=mib, repeat=repeat,
                                  url=net + f"/download?size={mib * 1048576}",
                                  pid=net_pid)
            for volume, root in (("internal", "/srv/radxa-files"),
                                 ("USB1", "/mnt/usb/USB1")):
                for mib in (16, 64, 128):
                    for repeat in range(1, args.repeats + 1):
                        name = f".radxa-bench-{tag}-{mib}-{repeat}.bin"
                        url = file_url(base, volume, name)
                        try:
                            measured_http(args, writer, handle, kind="http", volume=volume,
                                          direction="upload", mib=mib, repeat=repeat,
                                          url=url, pid=web_pid, upload=files[mib],
                                          expected=201)
                            drop_file_cache(args, f"{root}/{name}")
                            measured_http(args, writer, handle, kind="http", volume=volume,
                                          direction="download", mib=mib, repeat=repeat,
                                          url=url, pid=web_pid)
                        finally:
                            status = curl(base + "/api/v1/files?" +
                                          urllib.parse.urlencode({"volume": volume,
                                                                  "path": name}),
                                          method="DELETE")[0]
                            if status not in (204, 409):
                                raise RuntimeError(f"cleanup failed: HTTP {status}: {name}")
            for volume, root in (("internal", "/srv/radxa-files"),
                                 ("USB1", "/mnt/usb/USB1")):
                for mib in (64, 128):
                    for repeat in range(1, args.repeats + 1):
                        path = f"{root}/.radxa-bench-{tag}-{mib}-{repeat}.bin"
                        try:
                            measured_disk(args, writer, handle, volume=volume, root=root,
                                          direction="write", mib=mib, repeat=repeat, tag=tag)
                            measured_disk(args, writer, handle, volume=volume, root=root,
                                          direction="read", mib=mib, repeat=repeat, tag=tag)
                        finally:
                            ssh(args, "rm -f -- " + shlex.quote(path))
    print(f"Results: {args.output}", flush=True)


if __name__ == "__main__":
    main()
