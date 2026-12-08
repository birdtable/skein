#!/usr/bin/env bash
# What a pull request needs run: reads the change against its base and writes the jobs' switches to
# $GITHUB_OUTPUT (test.yml's changes job). Run from the checkout, with
#
#   BASE      the base the change is read against: the pull request's base sha, or the merge queue's
#   EVENT     the workflow's event name
#   HEAD_REF  the pull request's branch, or empty
#   LABELS    the pull request's labels, comma between, or empty
#   SELECT    the command that prints the packages the change reaches, one an import path a line;
#             the gate's own selection by default (task select, which reads gta and skein's policy)
#
# The selection reads only files the whole tree runs on when they change (go.mod, tools/, gate/,
# Taskfile.yml, .github/), so what it reads is the base's whenever it is used at all.
#
# It fails open: a selection that cannot be read, or a file or package gate/domains.txt cannot
# place, runs everything. What each job runs for, or that it is left out, goes to stderr.
set -uo pipefail

out=${GITHUB_OUTPUT:-/dev/stdout}
module=github.com/birdtable/skein
select=${SELECT:-go tool -modfile=tools/task.mod task select}

# The files a change touches, against the base it was made on.
files=$(git diff --name-only --no-renames "$BASE" HEAD) || files=""

# everything: a change to what every package builds or runs through, or to this selection.
tree_wide='^(go\.(mod|sum)$|tools/|gate/|hooks/|Taskfile\.yml$|\.github/|\.golangci|\.goreleaser|\.gitleaks|internal/tooling/fixtures/)'
docs_only='^(docs/|\.changes/)|\.md$'
has_label() { printf '%s\n' "${LABELS:-}" | tr ',' '\n' | grep -Fxq -- "$1"; }

# A pull request that changes only the workflows and the repo test over them runs nothing, a label
# or none: the next drain runs them. A drain's and the merge queue's never skip.
workflows_only='^(\.github/workflows/|internal/tooling/repo/ciworkflows_test\.go$)'
if [ "$EVENT" = pull_request ] && [[ "${HEAD_REF:-}" != drain-* ]] && [ -n "$files" ] &&
  ! printf '%s\n' "$files" | grep -Evq "$workflows_only"; then
  printf '%s\n' skip=true full=false docs=false test=false static=false hookgate=false pkgs= race= 'domains=[]' 'test_parts=[]' 'race_parts=[]' 'linked_parts=[]' systems=false page=false linked=false >>"$out"
  echo "changes: the workflows and their test alone: nothing runs" >&2
  exit 0
fi

full=false
why=""
everything() {
  full=true
  why="${why:+$why; }$1"
}
case "$EVENT" in
pull_request) ;;
*) everything "the event is $EVENT" ;;
esac
case "${HEAD_REF:-}" in drain-*) everything "a drain" ;; esac
has_label ci:full && everything "labelled ci:full"
[ -z "$files" ] && everything "the change could not be read"
wide=$(printf '%s\n' "$files" | grep -E "$tree_wide" | tr '\n' ' ')
[ -n "$wide" ] && everything "every package is built or run through $wide"
# A file under no path of the map, and neither a document nor the page's, is one this cannot place.
if [ "$full" = false ]; then
  lost=$(printf '%s\n' "$files" | grep -Ev "$docs_only|^(site|e2e)/" | awk '
    BEGIN { while ((getline l < "gate/domains.txt") > 0) if (l !~ /^#/ && split(l, f, " ") == 2) { sub(/\/\.\.\.$/, "", f[2]); row[++n] = f[2] } }
    length($0) { for (i = 1; i <= n; i++) if (index($0, row[i] "/") == 1) next; print }' | tr '\n' ' ')
  [ -n "$lost" ] && everything "no domain holds $lost"
fi

docs=false
if [ "$full" = false ] && ! printf '%s\n' "$files" | grep -Ev "$docs_only" | grep -q .; then
  docs=true
fi

# The packages, as ./path for go test, vet and lint, and the ones in the race list.
pkgs=""
race=""
if [ "$full" = false ]; then
  if sel=$(NO_COLOR=1 bash -c "$select" 2>/dev/null); then
    # task prefixes each line with its name, in colour: keep only the import paths
    pkgs=$(printf '%s\n' "$sel" | grep -Eo "$module/[[:alnum:]_./-]+" | sed -e "s|^$module/|./|" | sort -u | tr '\n' ' ')
    pkgs=${pkgs% }
  else
    everything "the selection could not be read"
    docs=false
  fi
fi
# A package the domain map does not place has no job to run in, so everything runs.
here=$(dirname "$0")
placed=""
if [ "$full" = false ] && [ -n "$pkgs" ]; then
  if ! placed=$(PKGS=$pkgs bash "$here/domains.sh") || printf '%s\n' "$placed" | grep -q '^? '; then
    everything "a package could not be placed in a domain"
    docs=false
    pkgs=""
  fi
fi
if [ "$full" = false ] && [ -f gate/race.txt ]; then
  for p in $pkgs; do
    grep -Fxq -- "${p#./}" gate/race.txt && race="$race $p"
  done
  race=${race# }
fi

# test: go test of the selection (or of the whole tree); static: the checks that read code.
test=false
static=false
if [ "$full" = true ]; then
  test=true
  static=true
elif [ "$docs" = false ]; then
  [ -n "$pkgs" ] && test=true
  static=true
fi

# hookgate: the hook binary's size, C code and start (task run IDS=hook-gate). It runs when the
# whole tree does (a drain, ci:full, a tree-wide change: go.mod and tools/ are in it) and when a
# change touches cmd/, internal/hook/ (the hook's own code) or the page the binary embeds (site/
# and its embed in internal/surfaces/view/web/).
# A change to some other package the binary links moves its size too, and is caught on the drain.
hookgate=$full
if [ "$hookgate" = false ] && printf '%s\n' "$files" | grep -Eq '^(cmd/|internal/hook/|internal/surfaces/view/web/|site/)'; then
  hookgate=true
fi

# The domains whose go test jobs run, in the map's order: every one on a whole-tree run, those that
# hold a package of the selection otherwise. test_parts are those jobs, a domain's tests in the
# parts gate/parts.txt gives it, and race_parts the race jobs the same way, over gate/race.txt's
# packages. static runs a job a domain.
mapped=$(awk '!/^#/ && NF == 2 && !seen[$1]++ { print $1 }' gate/domains.txt)
raced=""
if [ "$full" = true ]; then
  raced=$(PKGS=$(awk '!/^#/ && NF == 1 { print "./" $1 }' gate/race.txt | tr '\n' ' ') bash "$here/domains.sh")
elif [ -n "$race" ]; then
  raced=$(PKGS=$race bash "$here/domains.sh")
fi
has_domain() { printf '%s\n' "$1" | grep -q "^$2 "; }

domains=""
raced_domains=""
for d in $mapped; do
  if [ "$full" = true ] || { [ "$test" = true ] && has_domain "$placed" "$d"; }; then
    domains="$domains,\"$d\""
  fi
  if [ "$test" = true ] && has_domain "$raced" "$d"; then
    raced_domains="$raced_domains $d"
  fi
done
domains="[${domains#,}]"
# parts_of <domains>: their parts, as a JSON list
parts_of() {
  local list
  list=$(DOMAINS="$1" bash "$here/parts.sh" list) || return 1
  printf '[%s]' "$(printf '%s\n' "$list" | awk 'NF { printf "%s\"%s\"", (n++ ? "," : ""), $0 }')"
}
tested=$(printf '%s' "$domains" | tr -d '[]"' | tr ',' ' ')
test_parts=$(parts_of "$tested") || exit 1
parts=$(parts_of "$raced_domains") || exit 1

# The jobs that run for some changes alone, each with what made it run.
#   systems  vet and build for each system: a reached package, or a changed file, has OS code
#   page     the page's tests: the view or the surfaces are reached, or the page or what serves it changed
#   linked   the linked-TMPDIR run: a domain that touches skein's folders is reached
reached=$(printf '%s\n' "$placed" | awk 'NF == 2 && !seen[$1]++ { print $1 }')
joined() { sort -u | tr '\n' ' ' | sed -e 's/ $//'; }
systems=$full
page=$full
linked=$full
systems_why=everything
page_why=everything
linked_why=everything
# documents alone reach the tests that read them, which the docs job runs, and nothing else
if [ "$full" = false ] && [ "$docs" = true ]; then
  systems_why="" page_why="" linked_why=""
elif [ "$full" = false ]; then
  os_file='_(darwin|linux|windows|unix|other|freebsd)(_(amd64|arm64))?(_test)?\.go$'
  os_code='^//go:build .*(darwin|linux|windows|unix|freebsd)|runtime\.GOOS'
  systems_why=$({
    printf '%s\n' "$files" | grep -E "$os_file"
    for p in $pkgs; do
      git ls-files -- ":(glob)${p#./}/*.go" | grep -E "$os_file"
      git grep -l -E "$os_code" -- ":(glob)${p#./}/*.go"
    done
  } | joined)
  page_why=$({
    printf '%s\n' "$reached" | grep -Ex 'view|surfaces'
    printf '%s\n' "$files" | grep -E '^(site|e2e)/|^internal/cli/cmd/view|^internal/surfaces/cli/root/|^cmd/skein/'
  } | joined)
  linked_why=$(printf '%s\n' "$reached" | grep -Ex 'kernel|facts|adapters' | joined)
  [ -n "$systems_why" ] && systems=true
  [ -n "$page_why" ] && page=true
  [ -n "$linked_why" ] && linked=true
fi
# linked_parts: the parts of every domain that holds one of linked-tmp's packages
linked_parts='[]'
if [ "$linked" = true ]; then
  held=$(PKGS=$(bash "$here/parts.sh" linked | tr '\n' ' ') bash "$here/domains.sh") || exit 1
  linked_parts=$(parts_of "$(for d in $mapped; do has_domain "$held" "$d" && printf '%s ' "$d"; done)") || exit 1
fi

# says <job> <true or false> <what made it run>
says() {
  if [ "$2" = true ]; then echo "$1: runs, for $3"; else echo "$1: left out"; fi
}
{
  if [ "$full" = true ]; then
    echo "changes: everything runs: $why"
  else
    echo "changed: $(printf '%s\n' "$files" | joined)"
  fi
  for d in $mapped; do
    in=false
    case "$domains" in *"\"$d\""*) in=true ;; esac
    if [ "$full" = true ]; then of=everything; else of=$(printf '%s\n' "$placed" | awk -v d="$d" '$1 == d { print $2 }' | joined); fi
    says "go test $d, static $d" "$in" "$of"
    in=false
    case "$parts" in *"\"$d\""* | *"\"$d "*) in=true ;; esac
    says "race $d" "$in" "its packages in gate/race.txt"
  done
  says "vet and build" "$systems" "$systems_why"
  says "page tests" "$page" "$page_why"
  says "linked TMPDIR" "$linked" "$linked_why"
  says "hook gate" "$hookgate" "the hook, the binary or its page, or everything"
  says "static modules and workflows" "$full" everything
  says "docs" "$docs" "documents alone"
} >&2

{
  echo "systems=$systems"
  echo "page=$page"
  echo "linked=$linked"
  echo "skip=false"
  echo "full=$full"
  echo "docs=$docs"
  echo "test=$test"
  echo "static=$static"
  echo "hookgate=$hookgate"
  echo "pkgs=$pkgs"
  echo "race=$race"
  echo "domains=$domains"
  echo "test_parts=$test_parts"
  echo "race_parts=$parts"
  echo "linked_parts=$linked_parts"
} >>"$out"
{
  echo "changes: full=$full docs=$docs test=$test static=$static hookgate=$hookgate"
  echo "packages: ${pkgs:-none}"
} >&2
