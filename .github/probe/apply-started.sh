#!/usr/bin/env bash
# Puts the started budget, from the checkout FROM, into the tree SIDE of another release.
set -euo pipefail
side=$1 from=$2
t=internal/tooling
cp "$from"/$t/perf/{fleetdb,fleetdb_test,recent,fillfleet,jobruns,started,talk,silent_calls}.go "$from"/$t/perf/started.json "$side/$t/perf/"
cp "$from/$t/clitest/hookrun.go" "$side/$t/clitest/"
cp "$from/$t/acceptance/startedbudget_test.go" "$side/$t/acceptance/"
if [ -d "$side/cmd/skein-database" ]; then
  cp "$from/$t/perf/silent.go" "$side/$t/perf/"; rm -f "$side/$t/perf/started_test.go" "$side/$t/perf/silent_test.go"
  cp "$from/$t/acceptance/silentbudget_test.go" "$side/$t/acceptance/"
else
  python3 -I "$from/.github/probe/old.py" "$side" "$from"
fi
