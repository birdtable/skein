#!/bin/bash
# The resident pages of a skein-engine with and without skein's command tree, each with no fleet,
# beside its skein-database with the machine's empty database alone. $1 is the skein tree.
set -eu
P=$(cd "$(dirname "$0")" && pwd); cd "$1"
for b in full cut; do mkdir -p /tmp/b/$b; done
build() { go build -trimpath -ldflags "-s -w" -o "$2/" "./cmd/$1"; }
build skein /tmp/b/full; build skein-database /tmp/b/full; build skein-engine /tmp/b/full
cp /tmp/b/full/skein /tmp/b/full/skein-database /tmp/b/cut/
git apply "$P/cut.patch"
echo "packages of the command tree left in the cut: $(go list -deps ./cmd/skein-engine | grep -c 'internal/cli/cmd\|cmd/internal/wire' || true)"
build skein-engine /tmp/b/cut
ls -l /tmp/b/full /tmp/b/cut | awk 'NF > 8 {print $5, $9}'
split() { # pid: MB resident by kind
  sudo awk -v n="$2" '/^[0-9a-f]+-[0-9a-f]+ /{k=($6=="")?"unnamed":($6 ~ /^\//)?(($6 ~ /skein/)?"program_file":"libraries"):($6 ~ /stack/)?"stack":($6 ~ /heap/)?"heap":"other"}
    /^Rss:/{r[k]+=$2;t+=$2} /^Anonymous:/{a+=$2} END{printf "  %-15s rss %.1f MB, anonymous %.1f",n,t/1024,a/1024; for(k in r) printf ", %s %.1f",k,r[k]/1024; print ""}' "/proc/$1/smaps"; }
for b in full cut cut full full cut; do
  h=$(mktemp -d /tmp/h.XXXX); mkdir -p "$h/run" "$h/state" "$h/config"; chmod 700 "$h/run"
  env -i HOME="$h" PATH="$PATH" XDG_RUNTIME_DIR="$h/run" XDG_STATE_HOME="$h/state" XDG_CONFIG_HOME="$h/config" "/tmp/b/$b/skein-engine" >"$h/log" 2>&1 &
  e=$!; sleep 100
  echo "== $b"; split $e skein-engine || { tail -5 "$h/log"; continue; }
  d=$(pgrep -P $e skein-database || pgrep -u "$(id -u)" skein-database | tail -1 || true)
  [ -z "$d" ] || split "$d" skein-database
  kill $e; wait $e || true; for k in $(seq 20); do pgrep -u "$(id -u)" skein-database >/dev/null || break; [ -n "$d" ] && kill "$d" 2>/dev/null || true; sleep 1; done
done
