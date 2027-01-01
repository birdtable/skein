#!/bin/bash
# Lays the Engine's start probe over the skein tree in folder $1.
set -eu
P=$(cd "$(dirname "$0")" && pwd)
cd "$1"
f=internal/tooling/acceptance/budgetrun_test.go
sed 's/context.WithTimeout(t.Context(), 10\*time.Minute)/context.WithTimeout(t.Context(), 90*time.Minute)/' $f > $f.new; mv $f.new $f
grep -q '90\*time.Minute' $f
# every 30 s, with the CPU spent so far
sed -e 's/n%300 == 0/n%150 == 0/' -e 's/top, before))$/top, before), fmt.Sprintf("| cpu_s %.2f", cpuNow().Seconds()))/' "$P/memprobe.go.txt" > cmd/skein-engine/memprobe.go
grep -q cpuNow cmd/skein-engine/memprobe.go
cp "$P/engine_start.go.txt" cmd/skein-engine/probestart.go
cp "$P/probe_engine_test.go.txt" internal/tooling/acceptance/probe_engine_test.go
