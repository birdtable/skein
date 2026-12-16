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

// A branch push's second lint run, the darwin one, is for the folders that build other files there
// than on linux: a folder with the same files reads the same to a linter, and its second run was
// half of lint's minute and a half.
//
// What it costs when this fails: the darwin run lints every changed folder again, or skips a folder
// whose darwin files differ, and a finding only that system's file makes goes unseen until the drain.
func TestLintdirsUnlikeKeepsTheFoldersWhoseFilesDifferBetweenSystems(t *testing.T) {
	t.Parallel()
	list := func(goos string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "join .GoFiles") {
			switch goos {
			case "linux":
				return []byte("example.com/acme/same a.go  a_test.go \nexample.com/acme/split a.go,p_linux.go  \nexample.com/acme/only a.go  \n"), nil
			default:
				return []byte("example.com/acme/same a.go  a_test.go \nexample.com/acme/split a.go,p_darwin.go  \nexample.com/acme/only a.go  \nexample.com/acme/new b.go  \n"), nil
			}
		}
		return []byte("example.com/acme/same example.com/acme keep\nexample.com/acme/split example.com/acme keep\nexample.com/acme/new example.com/acme keep\n"), nil
	}
	var out bytes.Buffer
	if code := lintdirsUnlike(list, "linux", []string{"./same", "./split", "./new"}, &lines{w: &out}, &lines{w: &bytes.Buffer{}}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got, want := strings.Fields(out.String()), []string{"./split", "./new"}; !slices.Equal(got, want) {
		t.Errorf("kept %q, want %q", got, want)
	}
	var errs bytes.Buffer
	broken := func(string, ...string) ([]byte, error) { return nil, errors.New("exit status 1") }
	if code := lintdirsUnlike(broken, "linux", []string{"./x"}, &lines{w: &bytes.Buffer{}}, &lines{w: &errs}); code != 1 || !strings.Contains(errs.String(), "gate lintdirs: go list") {
		t.Errorf("a failing go list gave exit %d, %q", code, errs.String())
	}
}

// task lint's branch push asks for the darwin folders unlike linux's, and a full push for all of them.
func TestTaskLintRunsDarwinOnlyOnFoldersUnlikeLinuxOnABranchPush(t *testing.T) {
	t.Parallel()
	block := taskBlock(read(t, "Taskfile.yml"), "lint")
	if !strings.Contains(block, "GOOS=darwin {{.GATE}} lintdirs {{if not .FULL}}-unlike linux {{end}}{{.DIRS}}") {
		t.Errorf("task lint's darwin folders are not unlike linux's on a branch push alone:\n%s", block)
	}
}
