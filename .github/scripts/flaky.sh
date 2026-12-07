#!/usr/bin/env bash
# The weekly flake hunt's three steps (.github/workflows/weekly-hunt.yml):
#   flaky.sh names               a job's log on stdin; each failed test as "package<TAB>test", and
#                                "package<TAB>-" for a package that failed and named none
#   flaky.sh find REPO SINCE     the names of every job that failed and then passed on a rerun, in
#                                the repository's runs since SINCE (YYYY-MM-DD)
#   flaky.sh hunt PKG TEST COUNT the test COUNT times plain and COUNT times under -race, a line each
#                                with its failure rate
# A log is not trusted: only a name of this module's, spelled as Go spells one, gets through.
set -euo pipefail

names() {
  awk '
    { sub(/\r$/, ""); sub(/^[0-9]+-[0-9]+-[0-9]+T[0-9:.]+Z /, "") }
    /^ *--- FAIL: / { n = $3; sub(/\/.*/, "", n); seen[n] = 1 }
    /^ok  \t/ { for (n in seen) delete seen[n] }
    /^FAIL\t/ {
      split($0, f, /[\t ]+/); any = 0
      for (n in seen) { print f[2] "\t" n; any = 1; delete seen[n] }
      if (!any) print f[2] "\t-"
    }
  ' | LC_ALL=C grep -E $'^github\\.com/birdtable/skein(/[A-Za-z0-9_.-]+)*\t((Test|Fuzz)[A-Za-z0-9_]*|-)$' || true
}

find_flaky() {
  local repo=$1 since=$2 raw="" runs run jobs ids id log
  # a gh that holds back a log's colour codes takes the flag; an older one does not know it
  # read whole first: grep -q on the pipe would end gh early and fail the pipeline
  [[ $(gh api --help) == *--allow-escape-sequences* ]] && raw=--allow-escape-sequences
  runs=$(gh api --paginate "repos/$repo/actions/runs?created=%3E%3D$since&per_page=100" \
    --jq ".workflow_runs[] | select(.run_attempt > 1 and .head_repository.full_name == \"$repo\") | .id")
  for run in $runs; do
    jobs=$(gh api --paginate "repos/$repo/actions/runs/$run/jobs?filter=all&per_page=100" \
      --jq '.jobs[] | [.id, .run_attempt, .conclusion, .name] | @tsv')
    ids=$(awk -F'\t' '
      $3 == "success" && $2 + 0 > ok[$4] { ok[$4] = $2 + 0 }
      $3 == "failure" { job[$1] = $4; at[$1] = $2 + 0 }
      END { for (i in job) if (ok[job[i]] > at[i]) print i }' <<< "$jobs")
    for id in $ids; do
      if log=$(gh api $raw "repos/$repo/actions/jobs/$id/logs"); then
        names <<< "$log"
      else
        echo "unread: the log of job $id, run $run" >&2
        return 1
      fi
    done
  done
}

hunt() {
  local pkg=$1 test=$2 count=$3 status=0 pass out rc fails
  out=$(mktemp)
  for pass in plain race; do
    local flags=()
    [ "$pass" = race ] && flags=(-race)
    rc=0
    go test ${flags[@]+"${flags[@]}"} -run "^$test\$" -count="$count" -timeout 100m "$pkg" > "$out" 2>&1 || rc=$?
    cat "$out" >&2
    fails=$(grep -c -- "^--- FAIL: $test (" "$out" || true)
    if grep -q 'no tests to run' "$out"; then
      echo "$pkg $test, $pass: no such test at this commit"
    elif [ "$rc" = 0 ]; then
      echo "$pkg $test, $pass: 0 of $count failed"
    elif [ "$fails" = 0 ] || grep -qE '^panic: ' "$out"; then
      echo "$pkg $test, $pass: FAILED and did not finish, no rate"
      status=1
    else
      echo "$pkg $test, $pass: FAILED $fails of $count"
      status=1
    fi
  done
  rm -f "$out"
  return "$status"
}

case "${1:-}" in
  names) names ;;
  find) find_flaky "$2" "$3" | LC_ALL=C sort -u ;;
  hunt) hunt "$2" "$3" "$4" ;;
  *) echo "usage: flaky.sh names | find REPO SINCE | hunt PKG TEST COUNT" >&2; exit 2 ;;
esac
