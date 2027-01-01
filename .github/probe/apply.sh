#!/bin/bash
# put the busy probe into the skein tree at $1, from the folder $2
set -e
cd "$1"
cp "$2/probefill.go.txt" internal/tooling/perf/probefill.go
cp "$2/busy_test.go.txt" internal/tooling/acceptance/busy_test.go
perl -pi -e 's/^\tProject = "acme"$/\tProject = "tidy"/' internal/tooling/perf/fleetdb.go
perl -pi -e 's/fmt\.Sprintf\("agent-%03d", i\)/fmt.Sprintf("builder-%d", i+1)/' internal/tooling/perf/fleetgen.go
f=internal/tooling/acceptance/silentbudget_test.go
perl -pi -e "s/^const silentAgents = 9\$/const silentAgents = ${PROBE_AGENTS:-44}/" $f
perl -0pi -e 's/10\*time\.Minute\)\n\tdefer cancel\(\)/60*time.Minute)\n\tdefer cancel()/; s/(\t\/\/ The cold cycle:)/\tprobeFill(t, env)\n$1/; s/(\tplugin, err := runtimeclaude\.HooksJSON)/\tif probeBusy(t, dir, env) {\n\t\tt.SkipNow()\n\t}\n$1/' $f
grep -q '"tidy"' internal/tooling/perf/fleetdb.go; grep -q 'builder-%d' internal/tooling/perf/fleetgen.go
test "$(grep -c 'probeFill(t, env)\|probeBusy(t, dir, env)\|60\*time.Minute\|silentAgents = [0-9]' $f)" -ge 4
# the test's own process has its environment emptied: the settings are written into it
for v in DAYS WINDOW AFTER PERIOD REST; do n=PROBE_$v; [ -z "${!n}" ] || perl -pi -e "s/(\"$n\", )[0-9]+/\${1}${!n}/" internal/tooling/acceptance/busy_test.go; done
grep -n '"PROBE_' internal/tooling/acceptance/busy_test.go
if [ -n "$PROBE_PROFILE" ]; then
  for p in skein-engine skein-database; do [ ! -d cmd/$p ] || sed "s/PROBE_SPAN/$((PROBE_WINDOW - 5))/" "$2/pprof_main.go.txt" >cmd/$p/zz_probe.go; done
  # counts skein-database's statements and commits over the same window
  d=internal/database/store
  if [ -f $d/hot.go ]; then
    sed "s/PROBE_SPAN/$((PROBE_WINDOW - 5))/g" "$2/tally.go.txt" >$d/zz_tally.go
    perl -pi -e 's/^(\trecordStmt\(ctx, q, args, \w+\))$/$1\n\tprobeStmt(q)/' $d/hot.go
    perl -pi -e 's/^(\tw\.commits\.Add\(1\))$/$1\n\tdefer probeCommit(w, batch)()/' $d/writer.go
    test "$(cat $d/hot.go $d/writer.go | grep -c 'probeStmt(q)\|probeCommit(w, batch)')" = 3
  fi
fi
