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
# It fails open: a selection that cannot be read, or a change it cannot place, runs everything.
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
  printf '%s\n' skip=true full=false docs=false test=false static=false hookgate=false pkgs= race= 'shards=[]' >>"$out"
  echo "changes: the workflows and their test alone: nothing runs" >&2
  exit 0
fi

full=false
case "$EVENT" in
pull_request) ;;
*) full=true ;;
esac
case "${HEAD_REF:-}" in drain-*) full=true ;; esac
has_label ci:full && full=true
[ -z "$files" ] && full=true
printf '%s\n' "$files" | grep -Eq "$tree_wide" && full=true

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
    echo "the selection could not be read: everything runs" >&2
    full=true
    docs=false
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

# The shards that have packages: all four on a whole-tree run, those that hold a share of the
# selection otherwise (shard.sh), so a change that reaches one package runs one job and one that
# reaches the repo's tests as well runs two.
shards="[]"
if [ "$full" = true ]; then
  shards="[1,2,3,4]"
elif [ "$test" = true ]; then
  # a split that cannot be read runs all four, never none
  shards=""
  here=$(dirname "$0")
  for n in 1 2 3 4; do
    if ! got=$(SHARD=$n PKGS=$pkgs bash "$here/shard.sh"); then
      echo "the shards could not be split: all run" >&2
      shards=",1,2,3,4"
      break
    fi
    if [ -n "$got" ]; then shards="$shards,$n"; fi
  done
  shards="[${shards#,}]"
fi

{
  echo "skip=false"
  echo "full=$full"
  echo "docs=$docs"
  echo "test=$test"
  echo "static=$static"
  echo "hookgate=$hookgate"
  echo "pkgs=$pkgs"
  echo "race=$race"
  echo "shards=$shards"
} >>"$out"
{
  echo "changes: full=$full docs=$docs test=$test static=$static hookgate=$hookgate"
  echo "packages: ${pkgs:-none}"
} >&2
