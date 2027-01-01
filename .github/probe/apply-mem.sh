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
  # a tree whose quiet fleet does not keep its client is given the field again
  grep -qE '^[[:space:]]+client +engineclient\.Client' internal/tooling/acceptance/silentbudget_test.go ||
    perl -pi -e 's/^(type quietMachine struct \{)$/$1\n\tclient engineclient.Client/; s/return quietMachine\{watched:/return quietMachine{client: client, watched:/' internal/tooling/acceptance/silentbudget_test.go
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
# PROBE_NOUI=1 is the database's program without the terminal packages its main alone uses
if [ -n "$PROBE_NOUI" ]; then
  perl -0pi -e 's/os\.Exit\(look\.MainFunc\(name, func\(ctx context\.Context, args \[\]string\) int \{/ctx, stop := goproc.StopContext(context.Background())\n\tdefer stop()\n\tos.Exit(func(ctx context.Context, args []string) int {/; s/\}, look\.Brand\{.*?\)\.\.\.\)\)\)\n/}(ctx, os.Args[1:]))\n/; s/\n\/\/ session is what.*?\nfunc session\(\).*?\n\}\n/\n/s; s/\tlook "[^\n]*\n//; s/\tskeinui "[^\n]*\n//' cmd/skein-database/main.go
  go list -deps ./cmd/skein-database | grep -c charm | sed 's/^/terminal packages left in skein-database: /' || true
  go vet ./cmd/skein-database
fi
# PROBE_NM=1 keeps each program's symbols with their sizes
if [ -n "$PROBE_NM" ]; then
  mkdir -p /tmp/skein-probe/out
  for p in cmd/skein-engine cmd/skein-database; do [ ! -d $p ] || { mkdir -p /tmp/skein-probe/nm && go build -o /tmp/skein-probe/nm/ ./$p && go tool nm -size -sort size /tmp/skein-probe/nm/${p#cmd/} >/tmp/skein-probe/out/nm-${p#cmd/}.txt; }; done
  rm -rf /tmp/skein-probe/nm
fi
# PROBE_SQLCOUNT=1 counts each statement: its calls, its time and what it read from the file
if [ -n "$PROBE_SQLCOUNT" ]; then
  cp "$2/sqlcount.go.txt" internal/database/store/zz_sqlcount.go
  perl -pi -e 's/^(func \(c \*hotConn\) (?:exec|query)\(.*\{)$/$1\n\tdefer sqlCount(q)()/' internal/database/store/hot.go
  [ "$(grep -c 'defer sqlCount' internal/database/store/hot.go)" = 2 ]
fi
# PROBE_GIVES=1 writes a line for each try to give a whole read's memory back: what came of it and its time
if [ -n "$PROBE_GIVES" ]; then
  cp "$2/gives.go.txt" internal/database/store/zz_gives.go
  f=internal/database/store/wholeread.go
  perl -0pi -e '
    s/(\terr := w\.alone\(ctx, "give a whole read)/\tasked := time.Now()\n\tdefer func() { gave("asked", 0, asked) }()\n$1/;
    s/(\t\tif held <= blocksKept \{\n)/$1\t\t\tgave("small", held, time.Now())\n/;
    s/(\t\tif w\.s\.db\.Stats\(\)\.InUse > 0 \{\n)/$1\t\t\tgave("in use", held, time.Now())\n/;
    s/(\t\tswapped, err := c\.swap\()/\t\tbegan := time.Now()\n$1/;
    s/(\t\tif swapped \{\n)/\t\tgave(fmt.Sprintf("swapped %t %v", swapped, err), held, began)\n$1/;
  ' $f
  [ "$(grep -c 'gave(' $f)" = 4 ]
fi
go vet ./cmd/skein-engine ./internal/tooling/acceptance
