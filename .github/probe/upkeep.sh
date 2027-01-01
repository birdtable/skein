#!/bin/bash
# each piece of work of the store, alone on the filled database in a process of its own, a limit at a
# time and there and back: $1 the tree, $2 this folder, $3 the limits, $4 the work
cd "$1" || exit 1
bash "$2/apply.sh" "$1" "$2" || exit 1
cp "$2/upfill_test.go.txt" internal/tooling/perf/upfill_test.go
cp "$2/upkeep_test.go.txt" internal/database/store/zz_upkeep_test.go
perl -0pi -e 's/func copyShare\(\) spec.DatabaseShare \{\n.*?\n\}/func copyShare() spec.DatabaseShare { return probeShare }\n\nvar probeShare = spec.DatabaseShare{Threads: 2, Memory: 1 << 30}/s' internal/database/store/copy.go
grep -q 'return probeShare' internal/database/store/copy.go || exit 1
mkdir -p /tmp/skein-probe/up /tmp/skein-probe/bin/
go test ./internal/tooling/perf -run '^TestProbeUpfill$' -count=1 -v -timeout 60m 2>&1 | tail -5
ls -l /tmp/skein-probe/up/*/* 2>/dev/null | head
go test -c -o /tmp/skein-probe/bin/ ./internal/database/store || exit 1
back=; for m in $3; do back="$m $back"; done
for m in $3 $back; do for op in $4; do
  echo "$op ${m//\// }" >/tmp/skein-probe/op
  (cd internal/database/store && /tmp/skein-probe/bin/store.test -test.run '^TestProbeUpkeep$' -test.v -test.timeout 8m 2>&1 | grep 'UPKEEP\|panic\|FAIL' | cut -c1-900)
done; done
