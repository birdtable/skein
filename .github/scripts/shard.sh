#!/usr/bin/env bash
# The packages of one go test shard, as ./path, one a line (test.yml's shard job). Run from the
# checkout with SHARD set to the shard's number. A pull request that is not tree-wide has the one
# shard 0, which takes the packages the change reaches (PKGS). A whole-tree run splits the module's
# packages: gate/shards.txt pins the slow ones, "<shard> <path>" a line, and the rest go by a
# checksum of their path, so a new package lands in some shard without a list to edit.
# SHARDS is the count (4 when unset). SHARD_ALL, when set, is the package list in place of
# `go list ./...`, one path under the module a line (the test's).
set -euo pipefail

shard=${SHARD:?SHARD is not set}
shards=${SHARDS:-4}

if [ "$shard" = 0 ]; then
	printf '%s\n' ${PKGS:-} | grep . || true
	exit 0
fi

if [ -n "${SHARD_ALL+x}" ]; then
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
