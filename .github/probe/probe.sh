#!/bin/bash
# What each process of a quiet fleet does at rest: its threads' switches and CPU
# over two minutes with a CPU profile, then its system calls.
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
out=/tmp/skein-probe/out/$(cat /tmp/skein-probe/side); mkdir -p "$out"
threads() { for d in /proc/$1/task/*; do
  awk -v tid="${d##*/}" -v comm="$(cat $d/comm)" -v cpu="$(sed 's/.*) //' $d/stat | awk '{print $12+$13}')" \
    -v ns="$(awk '{print $1}' $d/schedstat)" '/^voluntary/{print tid, comm, $2, ns, cpu}' $d/status; done; }
memory() { for w in "$@"; do echo "== memory ${w%:*} $when: $(awk '/^VmRSS|^VmHWM/{printf "%s %.1f MB ",$1,$2/1024}' /proc/${w#*:}/status) PSS $(awk '/^Pss:/{printf "%.1f",$2/1024}' /proc/${w#*:}/smaps_rollup) MB"; done; }
sleep 20
when=start memory "$@"
for w in "$@"; do threads "${w#*:}" >"$out/${w%:*}.t0"; done
for w in "$@"; do n=${w%:*}
  sudo perf record -q -e cpu-clock -F 4000 -g -p "${w#*:}" -o "$out/$n.perf" -- sleep 120 >/dev/null 2>&1 &
done
sleep 120
for w in "$@"; do threads "${w#*:}" >"$out/${w%:*}.t1"; done
when=end memory "$@"
wait
for w in "$@"; do n=${w%:*}
  echo "== $n: thread, name, wake-ups a second, CPU ms a minute"
  awk 'NR==FNR{v[$1]=$3;c[$1]=$4;next}{dv=($3-v[$1])/120;dc=($4-c[$1])/2e6;tv+=dv;tc+=dc;if(dv>0.02||dc>0.05)printf "%s %s %.2f %.2f\n",$1,$2,dv,dc}END{printf "all %.2f a second, %.2f ms a minute (%.3f %% of a core), %d threads\n",tv,tc,tc/600,FNR}' "$out/$n.t0" "$out/$n.t1" | sort -k3 -nr
done
for w in "$@"; do n=${w%:*}
  echo "== $n: CPU by thread name"; sudo perf report -i "$out/$n.perf" --no-children -g none --sort comm --stdio 2>/dev/null | grep -v '^#' | grep . | head -12
  echo "== $n: CPU by symbol, its own"; sudo perf report -i "$out/$n.perf" --no-children -g none --sort sym --stdio 2>/dev/null | grep -v '^#' | grep . | head -45
  echo "== $n: CPU by symbol, with what it calls"; sudo perf report -i "$out/$n.perf" --children -g none --sort sym --stdio 2>/dev/null | grep -v '^#' | grep . | grep -E 'skein|main\.|runtime\.|duckdb|net/http|syscall' | head -110
done
for w in "$@"; do n=${w%:*}
  sudo perf record -q -e sched:sched_switch --filter 'prev_state > 0' -g -p "${w#*:}" -o "$out/$n.sched.perf" -- sleep 120 >/dev/null 2>&1 &
done; wait
for w in "$@"; do n=${w%:*}
  sudo perf script -i "$out/$n.sched.perf" -F comm,tid,ip,sym 2>/dev/null | awk 'function put(){if(st!="")c[st]++;st=""}
    /^$/{put();next} /^[^ \t]/||/^ *[^ ]+ +[0-9]+ *$/{put();st=$1;next} {$1="";sub(/^ /,"");st=st ";" $0} END{put();for(k in c)print c[k],k}' | sort -nr >"$out/$n.sleeps"
  sudo rm -f "$out/$n.sched.perf"
  echo "== $n: $(awk '{t+=$1}END{printf "%.2f sleeps a second",t/120}' "$out/$n.sleeps"), the stacks they slept in, sleeps in 120 s"
  head -30 "$out/$n.sleeps" | cut -c1-1500
done
for w in "$@"; do n=${w%:*}
  sudo timeout 65 strace -f -tt -T -s 220 -p "${w#*:}" -o "$out/$n.strace" >/dev/null 2>&1 &
done; wait
for w in "$@"; do n=${w%:*} # each sample's stack on a line, the leaf first, and how often
  sudo perf script -i "$out/$n.perf" -F comm,tid,ip,sym 2>/dev/null | awk 'function put(){if(st!="")c[st]++;st=""}
    /^$/{put();next} /^[^ \t]/||/^ *[^ ]+ +[0-9]+ *$/{put();st=$1;next} {$1="";sub(/^ /,"");st=st ";" $0} END{put();for(k in c)print c[k],k}' | sort -nr >"$out/$n.folded"
  sudo rm -f "$out/$n.perf"
done
sudo chown -R "$(id -u)" "$out"
for w in "$@"; do n=${w%:*}
  echo "== $n: system calls in 65 s"; sed -E 's/^[0-9]+ +[0-9:.]+ //; s/<\.\.\. ([a-z0-9_]+) resumed.*/\1 resumed/; s/\(.*//' "$out/$n.strace" | sort | uniq -c | sort -nr | head -25
  echo "== $n: by thread and call"; awk '{split($3,a,"(");print $1,a[1]}' "$out/$n.strace" | sort | uniq -c | sort -nr | head -30
  echo "== $n: requests"; grep -oE '"(GET|POST|PUT|DELETE) [^ ]+' "$out/$n.strace" | sort | uniq -c | sort -nr | head -30
done
