#!/usr/bin/env bash
# Where gate/domains.txt places packages. Run from the checkout. With DOMAIN set it prints that
# domain's packages, as ./path, one a line (test.yml's go test and race jobs); without, a line
# "<domain> ./path" for each, the domain "?" where no row places it (changes.sh). The packages are
# the module's, or when PKGS is set (a change that is not tree-wide, or the race list) those, as
# ./path words. DOMAIN_ALL, when set, is the list in place of the module's own, one path under the
# module a line (the test's).
set -euo pipefail

if [ -n "${PKGS:-}" ]; then
	all=$(printf '%s\n' $PKGS | sed -e 's|^\./||')
elif [ -n "${DOMAIN_ALL+x}" ]; then
	all=$DOMAIN_ALL
else
	module=$(go list -m)
	all=$(go list ./... | sed -e "s|^$module/||" -e "s|^$module\$|.|")
fi

printf '%s\n' "$all" | awk -v want="${DOMAIN:-}" '
	FILENAME != "-" { if ($0 !~ /^#/ && NF == 2) { n++; domain[n] = $1; row[n] = $2 }; next }
	$0 == "" { next }
	{
		found = "?"
		for (i = 1; i <= n; i++) {
			r = row[i]
			under = sub(/\/\.\.\.$/, "", r)
			if ($0 == r || (under && index($0, r "/") == 1)) found = domain[i]
		}
		path = $0 == "." ? "./" : "./" $0
		if (want == "") print found, path
		else if (found == want) print path
	}
' gate/domains.txt -
