#!/usr/bin/env bash
# The parts of a domain's tests, from gate/parts.txt. Run from the checkout.
#
#   parts.sh list     the parts of the domains in DOMAINS (words), one a line
#   parts.sh flags    the go test flags that pick PART's tests, one word a line
#   parts.sh linked   linked-tmp's packages (the Taskfile's LINKED_PKGS), one a line
#
# A domain with no row is one part, named for it. A domain with rows has a part for each,
# "<domain> <family>", and "<domain> other" for the tests no row matches. A test goes to the first
# row that matches it (-run the row, -skip the rows before it), so it is in exactly one part.
set -euo pipefail

rows() { awk -v d="$1" '!/^#/ && NF == 3 && $1 == d { print $2, $3 }' gate/parts.txt; }

case "${1:-}" in
list)
	for d in ${DOMAINS:-}; do
		families=$(rows "$d" | awk '{ print $1 }')
		if [ -z "$families" ]; then
			echo "$d"
			continue
		fi
		for f in $families other; do echo "$d $f"; done
	done
	;;
flags)
	domain=${PART%% *}
	family=${PART#"$domain"}
	family=${family# }
	run=""
	earlier=""
	while read -r f re; do
		[ -n "$f" ] || continue
		if [ "$f" = "$family" ]; then
			run=$re
			break
		fi
		earlier="${earlier:+$earlier|}$re"
	done <<<"$(rows "$domain")"
	case "$family" in
	'') [ -z "$earlier" ] || { echo "parts.sh: $domain has families, and PART names none" >&2; exit 1; } ;;
	other) [ -n "$earlier" ] || { echo "parts.sh: $domain has no families" >&2; exit 1; } ;;
	*) [ -n "$run" ] || { echo "parts.sh: no part $PART" >&2; exit 1; } ;;
	esac
	[ -z "$run" ] || printf '%s\n' -run "$run"
	[ -z "$earlier" ] || printf '%s\n' -skip "$earlier"
	;;
linked)
	awk '/^  LINKED_PKGS: >-$/ { f = 1; next } f && /^    / { for (i = 1; i <= NF; i++) print $i; next } f { exit }' Taskfile.yml
	;;
*)
	echo "parts.sh: list, flags or linked" >&2
	exit 2
	;;
esac
