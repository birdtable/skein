# Each second: what the runner itself was doing, and what one small synced write took.
import os, time
def stat():
    f = [int(x) for x in open("/proc/stat").readline().split()[1:9]]
    return f
def psi(k):
    try:
        return int(open("/proc/pressure/" + k).readline().split("total=")[1])
    except OSError:
        return 0
def disks():
    w = ms = io = 0
    for l in open("/proc/diskstats"):
        p = l.split()
        if (p[2].startswith("nvme") and "p" not in p[2][4:]) or (p[2].startswith("sd") and not p[2][-1].isdigit()):
            w += int(p[7]); ms += int(p[10]); io += int(p[12])
    return w, ms, io
fd = os.open("/tmp/sample-sync", os.O_CREAT | os.O_WRONLY)
s, c, i, d, at = stat(), psi("cpu"), psi("io"), disks(), time.time()
print("# epoch busy% iowait% steal% psi_cpu_ms psi_io_ms writes ms_a_write disk_busy_ms sync_ms", flush=True)
while True:
    time.sleep(1)
    b = time.perf_counter(); os.pwrite(fd, b"x" * 4096, 0); os.fsync(fd); sync = (time.perf_counter() - b) * 1000
    s2, c2, i2, d2, at2 = stat(), psi("cpu"), psi("io"), disks(), time.time()
    t = [y - x for x, y in zip(s, s2)]; n = max(sum(t), 1); w = d2[0] - d[0]
    print("%.1f %.0f %.0f %.1f %d %d %d %.1f %d %.1f" % (at2, 100 * (n - t[3] - t[4] - t[7]) / n, 100 * t[4] / n, 100 * t[7] / n, (c2 - c) / 1000, (i2 - i) / 1000, w, (d2[1] - d[1]) / max(w, 1), d2[2] - d[2], sync), flush=True)
    s, c, i, d, at = s2, c2, i2, d2, at2
