package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

// task lint hands go vet and golangci-lint the folders the push changed, and a folder whose
// every Go file is //go:build cgo has no file for a run with cgo off: both stop on it (go vet
// "build constraints exclude all Go files", golangci-lint exit 7). lintdirs drops such a folder,
// and only such a folder.
//
// What it costs when this fails: every branch push that touches a cgo-only package, the engine's
// DuckDB ones among them, is red on the checks that cannot see it build.
func TestLintdirsDropsAFolderWithNoFileForThisBuild(t *testing.T) {
	t.Setenv("CGO_ENABLED", "0")
	var out, errs bytes.Buffer
	code := lintdirs(goList, []string{"./testdata/lintdirs/cgoonly", "./testdata/lintdirs/plain"}, &lines{w: &out}, &lines{w: &errs})
	if code != 0 || errs.Len() != 0 {
		t.Fatalf("lintdirs exited %d, stderr %q", code, errs.String())
	}
	if got, want := strings.Fields(out.String()), []string{"./internal/tooling/gate/testdata/lintdirs/plain"}; !slices.Equal(got, want) {
		t.Errorf("lintdirs kept %q, want %q", got, want)
	}
}

// A real error stays an error: a folder that is not there is kept for the checks to report, and
// go list failing to run is lintdirs' own failure, naming it.
func TestLintdirsKeepsWhatItCannotExplainAndFailsWhenGoDoes(t *testing.T) {
	t.Parallel()
	list := func(args ...string) ([]byte, error) {
		return []byte("./gone - keep\nexample.com/acme/cgoonly example.com/acme drop\nexample.com/acme/ok example.com/acme keep\nexample.com/acme example.com/acme keep\n"), nil
	}
	var out bytes.Buffer
	if code := lintdirs(list, []string{"./gone", "./cgoonly", "./ok"}, &lines{w: &out}, &lines{w: &bytes.Buffer{}}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got, want := strings.Fields(out.String()), []string{"./gone", "./ok", "."}; !slices.Equal(got, want) {
		t.Errorf("kept %q, want %q", got, want)
	}
	var errs bytes.Buffer
	broken := func(args ...string) ([]byte, error) { return []byte("no go here"), errors.New("exit status 1") }
	if code := lintdirs(broken, []string{"./x"}, &lines{w: &bytes.Buffer{}}, &lines{w: &errs}); code != 1 || !strings.Contains(errs.String(), "gate lintdirs: go list") {
		t.Errorf("a failing go list gave exit %d, %q", code, errs.String())
	}
}

// task lint asks lintdirs for each run's folders and runs nothing on an empty answer.
func TestTaskLintFiltersItsFoldersThroughLintdirs(t *testing.T) {
	t.Parallel()
	block := taskBlock(read(t, "Taskfile.yml"), "lint")
	for _, want := range []string{"GOOS=linux {{.GATE}} lintdirs", "GOOS=darwin {{.GATE}} lintdirs", `[ -z "$l" ] ||`, `[ -z "$d" ] ||`, `[ -z "$h" ] ||`} {
		if !strings.Contains(block, want) {
			t.Errorf("task lint has no %q:\n%s", want, block)
		}
	}
}
