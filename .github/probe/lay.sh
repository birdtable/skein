#!/bin/bash
# Lays the probe over the skein tree of ref $1 in folder $2, both sides with the fixture of $3.
set -eu
P=$(cd "$(dirname "$0")" && pwd)
git worktree add -f "$2" "$1" >/dev/null 2>&1
git -C "$2" checkout -q "$3" -- internal/tooling/perf internal/tooling/acceptance/budgetrun_test.go
cd "$2"
f=internal/tooling/acceptance/budgetrun_test.go
sed 's/context.WithTimeout(t.Context(), 10\*time.Minute)/context.WithTimeout(t.Context(), 90*time.Minute)/' $f > /tmp/f.go; mv /tmp/f.go $f
mkdir -p cmd/memshape; cp "$P/shape.go.txt" cmd/memshape/shape.go
cp "$P/counts.go.txt" cmd/memshape/counts.go
for p in skein-engine skein-database memshape; do cp "$P/memprobe.go.txt" cmd/$p/memprobe.go; done
cp "$P/probe_memory_test.go.txt" internal/tooling/acceptance/probe_memory_test.go
