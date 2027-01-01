# The busy window's seconds beside the slow hooks that began in them.
import re, sys
log, samples = open(sys.argv[1]).read(), [l.split() for l in open(sys.argv[2]) if l[0] != "#"]
m = re.search(r"PROBE busy (\d+) (\d+)", log)
if not m: sys.exit("no busy window in the log")
a, b = int(m[1]), int(m[2])
rows = [[float(x) for x in r] for r in samples if len(r) == 10 and a <= float(r[0]) <= b + 1]
slow = [(float(x), int(y), z) for x, y, z in re.findall(r"PROBE slow ([\d.]+) (\d+) (.*)", log)]
slow = [s for s in slow if a <= s[0] <= b]
names = "busy% iowait% steal% psi_cpu_ms psi_io_ms writes ms_a_write disk_busy_ms sync_ms".split()
at = lambda v, q: sorted(v)[int(q * (len(v) - 1))]
hit = {int(s[0] - a) for s in slow} 
print("JOIN seconds", len(rows), "with a slow hook", len(hit), "slow hooks", len(slow))
for k, n in enumerate(names, 1):
    v = [r[k] for r in rows]
    near = [r[k] for r in rows if int(r[0] - a) in hit or int(r[0] - a) - 1 in hit]
    far = [r[k] for r in rows if not (int(r[0] - a) in hit or int(r[0] - a) - 1 in hit)]
    say = lambda w: "none" if not w else "mean %.1f p50 %.1f p95 %.1f most %.1f" % (sum(w) / len(w), at(w, .5), at(w, .95), max(w))
    print("JOIN %-13s all: %s | slow seconds: %s | others: %s" % (n, say(v), say(near), say(far)))
for r in rows: print("RAW", *["%g" % x for x in [round(r[0] - a, 1)] + r[1:]], "slow=" + ",".join(str(s[1]) for s in slow if int(s[0] - a) == int(r[0] - a) - 1))
