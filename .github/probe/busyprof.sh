#!/bin/bash
# On a hosted runner alone: profiles each NAME:PID of a busy fleet for $1 seconds, all over
# one window: Go's own CPU profile, perf by frame pointers (Go and the kernel) and perf by
# DWARF (DuckDB).
export PATH=/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin
hz=$(cat /tmp/skein-probe/hz 2>/dev/null || echo 397); span=$1; shift; out=/tmp/skein-probe/out; mkdir -p $out
for w in "$@"; do kill -USR2 "${w#*:}"; n=${w%:*}
  sudo perf record -q -e cpu-clock -F 997 -g -p "${w#*:}" -o $out/$n.fp.perf -- sleep $span >/dev/null 2>$out/$n.fp.err &
  sudo perf record -q -e cpu-clock -F $hz --call-graph dwarf,16384 -p "${w#*:}" -o $out/$n.dw.perf -- sleep $span >/dev/null 2>$out/$n.dw.err &
done
wait; sleep 3
for w in "$@"; do n=${w%:*}
  for k in fp dw; do
    sudo ls -l $out/$n.$k.perf; tail -3 $out/$n.$k.err
    sudo timeout 900 perf script --no-inline -i $out/$n.$k.perf -F comm,tid,ip,sym 2>/dev/null | awk 'function put(){if(st!="")c[st]++;st=""}
      /^$/{put();next} /^[^ \t]/||/^ *[^ ]+ +[0-9]+ *$/{put();st=$1;next} {$1="";sub(/^ /,"");st=st ";" $0} END{put();for(k in c)print c[k],k}' | sort -nr >$out/$n.$k.folded
    echo "== $n $k: $(awk '{n+=$1}END{print n+0}' $out/$n.$k.folded) samples, $(grep -c . $out/$n.$k.folded) stacks"
  done
  echo "== $n: by thread name"; awk '{n=$1;sub(/^[0-9]+ /,"");split($0,a,";");c[a[1]]+=n;t+=n}END{for(k in c)printf "%5.1f %% %s\n",100*c[k]/t,k}' $out/$n.fp.folded | sort -nr | head -15
  echo "== $n: own symbols"; awk '{n=$1;sub(/^[0-9]+ /,"");split($0,a,";");c[a[2]]+=n;t+=n}END{for(k in c)printf "%5.2f %% %s\n",100*c[k]/t,k}' $out/$n.fp.folded | sort -nr | head -50 | cut -c1-200
done
sudo chown -R "$(id -u)" $out
mkdir -p /tmp/skein-probe/raw; mv $out/*.perf /tmp/skein-probe/raw/
