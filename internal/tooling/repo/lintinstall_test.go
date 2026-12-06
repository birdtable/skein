package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// B-702, A-23 (#3537): golangci-lint is the version tools/golangci-lint.mod pins, run through go
// tool with that modfile, so the lint member runs one copy and a fresh clone never stops at
// "golangci-lint: command not found", and nothing runs a golangci-lint from the PATH. It runs for
// linux and darwin, the systems skein ships (A-27), with --allow-parallel-runners, and with a cache
// and a temp folder of the clone's own, where its lock is (B-334): by default it locks a file in
// the system's temp folder, and a second checkout's run beside it exits "parallel golangci-lint is
// running".
//
// What it costs when this fails: a clone with no golangci-lint on its PATH, or another version,
// fails the push's lint for a reason that says nothing about the change, or a red check that says
// nothing about the change whenever two checkouts lint at once.
func TestLintRunsTheClonesOwnPinnedGolangciLint(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	tf := string(b)
	if v := toolPin(t, root, "golangci-lint", "github.com/golangci/golangci-lint/v2"); v == "" {
		t.Fatal("tools/golangci-lint.mod pins no golangci-lint")
	}
	// the members run tools-bin's copy of what go tool builds from the modfile (#3816)
	if !strings.Contains(tf, "GOLANGCI: '{{.TOOLS}}/golangci-lint{{exeExt}}'") ||
		!strings.Contains(tf, `"$(go tool -n -modfile=tools/golangci-lint.mod golangci-lint)"`) {
		t.Error("the Taskfile does not run the golangci-lint go tool builds from tools/golangci-lint.mod")
	}
	lint := regexp.MustCompile(`(?s)\n  lint:\n.*?\n  [a-z-]+:\n`).FindString(tf)
	for _, want := range []string{"GOOS=linux GOLANGCI_LINT_CACHE={{.ROOT}}/.tools/golangci-lint/cache TMPDIR={{.OUT}} {{.GOLANGCI}} run --allow-parallel-runners",
		"GOOS=darwin GOLANGCI_LINT_CACHE={{.ROOT}}/.tools/golangci-lint/cache TMPDIR={{.OUT}} {{.GOLANGCI}} run --allow-parallel-runners"} {
		if !strings.Contains(lint, want) {
			t.Errorf("the lint member does not run %q", want)
		}
	}
	bare := regexp.MustCompile(`(?m)^[^#\n]*(^|[\s@|;(])golangci-lint (run|--version|version)`)
	for _, m := range bare.FindAllString(tf, -1) {
		t.Errorf("the Taskfile runs a bare golangci-lint from the PATH, not the pinned one: %q", strings.TrimSpace(m))
	}
	for _, gone := range []string{"golangci-path", "lint-changed", "lint"} {
		if _, err := os.Stat(filepath.Join(root, "scripts", gone)); err == nil {
			t.Errorf("scripts/%s is back; go tool -modfile names the one copy (A-23), and the Taskfile's lint is the one runner (#3450)", gone)
		}
	}
}
