#!/usr/bin/env bash
# The packages of one shard of the tests, as ./path, one a line (test.yml's shard jobs). Run from the
# checkout with SHARD set to the shard's number. The packages are the module's, or when PKGS is set
# (a pull request that is not tree-wide) the ones the change reaches, as ./path words. They split
# the same way in both: gate/shards.txt pins the slow ones, "<shard> <path>" a line, and the rest go
# by a checksum of their path, so a new package lands in some shard without a list to edit.
# SHARDS is the count (4 when unset). SHARD_ALL, when set, is the package list in place of
# the module's own, one path under the module a line (the test's).
set -euo pipefail

shard=${SHARD:?SHARD is not set}
shards=${SHARDS:-4}

if [ -n "${PKGS:-}" ]; then
	all=$(printf '%s\n' $PKGS | sed -e 's|^\./||')
elif [ -n "${SHARD_ALL+x}" ]; then
	all=$SHARD_ALL
else
	module=$(go list -m)
	all=$(go list ./... | sed -e "s|^$module/||" -e "s|^$module\$|.|")
fi

printf '%s\n' "$all" | while read -r p; do
	[ -n "$p" ] || continue
	want=$(awk -v p="$p" '$2 == p { print $1 }' gate/shards.txt 2>/dev/null || true)
	if [ -z "$want" ]; then
		want=$(($(printf '%s' "$p" | cksum | cut -d' ' -f1) % shards + 1))
	fi
	[ "$want" = "$shard" ] || continue
	case "$p" in .) echo ./ ;; *) echo "./$p" ;; esac
done
