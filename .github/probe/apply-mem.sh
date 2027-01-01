#!/bin/bash
# put the memory probe into the skein tree at $1, from the folder $2: PROBE_MODE=rest reads a
# quiet fleet of 9, anything else the busy fleet. PROBE_ENV (A=1,B=2) is set in both programs,
# PROBE_SQL (a='1',b=2) on every database, PROBE_FITMAX is the most MiB a database's share grows to.
set -e
cd "$1"
git checkout -q -f . && git clean -fdq
if [ "$PROBE_MODE" = rest ]; then
  cp "$2/probefill.go.txt" internal/tooling/perf/probefill.go
  cp "$2/busy_test.go.txt" internal/tooling/acceptance/busy_test.go
  perl -0pi -e 's/(\tfleet := quietFleet\(t, installedEngine\(t, nil\)\)\n)/$1\tif probeMemRest(t, fleet.client) {\n\t\treturn\n\t}\n/' internal/tooling/acceptance/silentbudget_test.go
  grep -q probeMemRest internal/tooling/acceptance/silentbudget_test.go
  export PROBE_MEMREST=1
else
  bash "$2/apply.sh" "$1" "$2"
fi
mkdir -p /tmp/skein-probe && echo "$(git rev-parse --short HEAD)-${PROBE_DAYS:-3}-${PROBE_AGENTS:-44}" >/tmp/skein-probe/fillkey
cp "$2/mem_test.go.txt" internal/tooling/acceptance/mem_test.go
export PROBE_MEM=1
for v in WINDOW MEM MEMREST; do n=PROBE_$v; [ -z "${!n}" ] || perl -pi -e "s/(\"$n\", )[0-9]+/\${1}${!n}/" internal/tooling/acceptance/{busy,mem}_test.go; done
c=cmd/skein-engine; [ ! -d cmd/skein-database ] || c=cmd/skein-database
cp "$2/mem_c.go.txt" $c/zz_memc.go
for p in skein-engine skein-database; do [ ! -d cmd/$p ] || sed "s|PROBE_ENV\"|${PROBE_ENV//,/ }\"|" "$2/mem_main.go.txt" >cmd/$p/zz_mem.go; done
s=internal/database/store/store.go
[ -z "$PROBE_SQL" ] || SQL="$PROBE_SQL" perl -pi -e 'if (/^\t\t"SET lock_configuration = true",/) { print "\t\t\"SET $_\",\n" for split /,/, $ENV{SQL} }' $s
[ -z "$PROBE_SQL" ] || git diff $s | grep '^+'
f=internal/kernel/spec/databaseshare.go
[ -z "$PROBE_FITMAX" ] || { perl -pi -e "s/^const MaxFittedDatabaseMemory = .*/const MaxFittedDatabaseMemory = $PROBE_FITMAX << 20/" $f; git diff $f | grep '^+const'; }
go vet ./cmd/skein-engine ./internal/tooling/acceptance
