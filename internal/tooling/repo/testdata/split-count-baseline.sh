#!/bin/sh
# split-count-baseline.sh <baseline.txt|folder> <folder>
#
# The split of #3064, kept so a rebase can run it again: it writes each "path count"
# line of the baseline (a single file, or a folder of per-package shards from #838) into
# <folder>/<package directory>/<file>.txt, the directory below internal/ with its slashes hyphens,
# one file per source file. It raises nothing and drops nothing: it prints the lines and the sum of
# the counts, and refuses to write over a folder that is there.
set -eu
[ $# -eq 2 ] || { echo "usage: $0 <baseline.txt|folder> <folder>" >&2; exit 2; }
src=$1 out=$2
[ ! -e "$out" ] || { echo "$out is there already: remove it to write it again" >&2; exit 1; }
mkdir -p "$out"
if [ -d "$src" ]; then all=$(cat "$src"/*.txt); else all=$(cat "$src"); fi
lines=$(printf '%s\n' "$all" | grep -v '^[[:space:]]*#' | grep -v '^[[:space:]]*$')
printf '%s\n' "$lines" | while read -r path count extra; do
	[ -n "$count" ] && [ -z "$extra" ] || { echo "not a path and a count: $path $count $extra" >&2; exit 1; }
	case $count in *[!0-9]*) echo "not a count: $path $count" >&2; exit 1 ;; esac
	pkg=$(printf '%s' "$(dirname "$path")" | sed 's|^internal/||' | tr / -)
	mkdir -p "$out/$pkg"
	f="$out/$pkg/$(basename "$path").txt"
	[ ! -e "$f" ] || { echo "$path is in $src twice" >&2; exit 1; }
	printf '%s %s\n' "$path" "$count" > "$f"
done
n=$(find "$out" -name '*.txt' | wc -l | tr -d ' ')
sum=$(find "$out" -name '*.txt' -exec cat {} + | awk '{s += $2} END {print s}')
want=$(printf '%s\n' "$lines" | awk '{s += $2; k++} END {print k " " s}')
[ "$n $sum" = "$want" ] || { echo "$out: wrote $n files summing $sum, the baseline has $want" >&2; exit 1; }
echo "$out: $n files, counts summing to $sum"
