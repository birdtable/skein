#!/usr/bin/env bash
# test.yml's prepare: birdtable/ci's go-lib runs it before each test, race, live, hunt and
# extra-check job, and a called workflow reads no env of its caller's. It writes the settings each of
# skein's tests runs under to $GITHUB_ENV: the module graph go may update, every test of a package
# (SKEIN_TEST=all) and the timeouts of a test and of an acceptance run.
set -euo pipefail
{
  echo GOFLAGS=-mod=mod
  echo SKEIN_TEST=all
  echo SKEIN_TEST_TIMEOUT=12m
  echo SKEIN_ACCEPT_TIMEOUT=12m
} >>"$GITHUB_ENV"
