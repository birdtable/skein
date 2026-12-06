package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// taskBlock is the text of the Taskfile task name: its line and every line
// below it to the next task, or "" when the Taskfile has no such task.
func taskBlock(taskfile, name string) string {
	m := regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + `:\n((?:(?:    .*|\s*)\n)+)`).FindStringSubmatch(taskfile)
	if m == nil {
		return ""
	}
	return m[1]
}

// task goldens-check is the gate for a golden file: it runs the golden tests
// with SKEIN_GOLDEN emptied, so they compare, then fails on any golden file the
// tree differs in. It must never write, and every package it lists must exist,
// so a package that moves cannot drop out of the gate unseen. (Ported from
// tooling/repo, where it held the Makefile's recipe, #3450 B2.)
//
// What it costs when this fails: a gate that is meant to catch a changed
// golden file rewrites it and passes, or runs the tests of a folder that is no
// longer there.
func TestGoldensCheckNeverWrites(t *testing.T) {
	t.Parallel()
	block := taskBlock(read(t, "Taskfile.yml"), "goldens-check")
	if block == "" {
		t.Fatal("the Taskfile has no goldens-check task")
	}
	if m := regexp.MustCompile(`SKEIN_GOLDEN=[^ ]`).FindString(block); m != "" {
		t.Errorf("goldens-check sets SKEIN_GOLDEN to a value, so it writes:\n%s", block)
	}
	for _, want := range []string{"SKEIN_GOLDEN= go test", "{{.GOLDEN_PKGS}}", "git diff --exit-code"} {
		if !strings.Contains(block, want) {
			t.Errorf("goldens-check lacks %q:\n%s", want, block)
		}
	}
	pkgs := regexp.MustCompile(`(?m)^\s+GOLDEN_PKGS:\s*(.*)$`).FindStringSubmatch(block)
	if pkgs == nil || len(strings.Fields(pkgs[1])) == 0 {
		t.Fatal("goldens-check holds no GOLDEN_PKGS")
	}
	for p := range strings.FieldsSeq(pkgs[1]) {
		if fi, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(p))); err != nil || !fi.IsDir() {
			t.Errorf("GOLDEN_PKGS lists %s, which is no folder", p)
		}
	}
}
