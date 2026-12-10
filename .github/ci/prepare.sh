#!/usr/bin/env bash
# test.yml's prepare: birdtable/ci's go-lib runs it before each test, race, live, hunt and
# extra-check job, and a called workflow reads no env of its caller's. It writes the settings each of
# skein's tests runs under to $GITHUB_ENV: the public Go module proxy alone, as a program that
# imports skein fetches it (no direct fetch from a repository), the module graph go may update,
# every test of a package (SKEIN_TEST=all) and the timeouts of a test and of an acceptance run.
#
# It fills the module cache first with go mod tidy through the proxy: TestRootModuleIsTidy runs it
# again offline, and a runner's cache holds only what a build asked for (go mod download alone leaves
# out the modules the dependencies' tests import). An untidy tree is not refused here: that test and
# go-lib's deps job say so.
set -euo pipefail
export GOPROXY=https://proxy.golang.org
if ! go mod tidy -diff >/dev/null; then
  echo "prepare: go mod tidy -diff would change go.mod or go.sum; TestRootModuleIsTidy and the deps job report it"
fi
{
  echo GOPROXY=https://proxy.golang.org
  echo GOFLAGS=-mod=mod
  echo SKEIN_TEST=all
  echo SKEIN_TEST_TIMEOUT=12m
  echo SKEIN_ACCEPT_TIMEOUT=12m
} >>"$GITHUB_ENV"
