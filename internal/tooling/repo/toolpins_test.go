package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// toolPin is the version, without its v, at which tools/<tool>.mod requires module, or "" when it
// does not. It is the one place a test reads a Go tool's pin.
func toolPin(t *testing.T, root, tool, module string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "tools", tool+".mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*(?:require\s+)?` + regexp.QuoteMeta(module) + `\s+v(\S+)`).FindStringSubmatch(string(b))
	if m == nil {
		return ""
	}
	return m[1]
}

// The Go tools skein runs, each pinned in tools/<tool>.mod with a tool line, and the module whose
// version is its pin.
func pinnedTools() []struct{ tool, module, pkg string } {
	return []struct{ tool, module, pkg string }{
		{"golangci-lint", "github.com/golangci/golangci-lint/v2", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint"},
		{"govulncheck", "golang.org/x/vuln", "golang.org/x/vuln/cmd/govulncheck"},
		{"gitleaks", "github.com/zricethezav/gitleaks/v8", "github.com/zricethezav/gitleaks/v8"},
		{"hatch", "github.com/birdtable/hatch", "github.com/birdtable/hatch/cmd/hatch"},
		{"changie", "github.com/miniscruff/changie", "github.com/miniscruff/changie"},
		{"go-licenses", "github.com/google/go-licenses/v2", "github.com/google/go-licenses/v2"},
		{"task", "github.com/go-task/task/v3", "github.com/go-task/task/v3/cmd/task"},
		{"gta", "github.com/digitalocean/gta", "github.com/digitalocean/gta/cmd/gta"},
		{"actionlint", "github.com/rhysd/actionlint", "github.com/rhysd/actionlint/cmd/actionlint"},
		{"gotestsum", "gotest.tools/gotestsum", "gotest.tools/gotestsum"},
		{"nameplate", "github.com/birdtable/go-nameplate", "github.com/birdtable/go-nameplate/cmd/nameplate"},
	}
}

// Each Go tool is pinned in tools/<tool>.mod and .sum, with a tool line; the push member
// tool-mods tidies each in a module of its own outside the clone, so a tidy sees the tool alone
// and skein stays one module (TestSkeinIsOneModule), and refuses a modfile that is not tidy; and
// the Taskfile names no Go tool's version, so the modfile is the one place it is written.
// GoReleaser is pinned by sha256 in tools.yaml for every platform the fleet runs.
//
// What it costs when this fails: two places name a tool's version and drift apart, or a modfile
// carries a module its tool does not need, and a tool's version moves without anyone writing it.
func TestEachGoToolIsPinnedInItsOwnTidyModfile(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mk, err := os.ReadFile(filepath.Join(root, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pinnedTools() {
		b, err := os.ReadFile(filepath.Join(root, "tools", p.tool+".mod"))
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`(?m)^tool ` + regexp.QuoteMeta(p.pkg) + `$`).Match(b) {
			t.Errorf("tools/%s.mod has no tool line for %s", p.tool, p.pkg)
		}
		if _, err := os.Stat(filepath.Join(root, "tools", p.tool+".sum")); err != nil {
			t.Errorf("tools/%s.mod has no .sum beside it: %v", p.tool, err)
		}
		if v := toolPin(t, root, p.tool, p.module); v == "" {
			t.Errorf("tools/%s.mod requires no %s", p.tool, p.module)
		} else {
			namesNoVersion(t, string(mk), p.tool, p.module, v)
		}
	}
	mods, err := filepath.Glob(filepath.Join(root, "tools", "*.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mods {
		name := strings.TrimSuffix(filepath.Base(m), ".mod")
		if !slices.ContainsFunc(pinnedTools(), func(p struct{ tool, module, pkg string }) bool { return p.tool == name }) {
			t.Errorf("tools/%s.mod is a tool this test does not hold: add it to pinnedTools", name)
		}
	}
	// the tidy check runs in a member, where the module cache is
	if !strings.Contains(string(mk), `for m in tools/*.mod; do d=$({{.G}} toolmod "$m") &&`) ||
		!strings.Contains(string(mk), `go -C "$d" mod tidy -diff -modfile="${m##*/}" || {`) {
		t.Error("the tool-mods member does not refuse a tools/*.mod that is not tidy")
	}
	goreleaserPinned(t, root, mk)
}

// namesNoVersion fails the test for each line of the Taskfile, outside a comment, that names
// tool's version v or its module at a version: the modfile is the one place it is written.
func namesNoVersion(t *testing.T, mk, tool, module, v string) {
	t.Helper()
	ver := regexp.MustCompile(`(^|[^0-9.])v?` + regexp.QuoteMeta(v) + `([^0-9.]|$)`)
	for line := range strings.SplitSeq(mk, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if strings.Contains(line, module+"@") || ver.MatchString(line) {
			t.Errorf("the Taskfile names %s's version, which tools/%s.mod holds: %s", tool, tool, strings.TrimSpace(line))
		}
	}
}

// goreleaserPinned fails the test unless tools.yaml pins GoReleaser by sha256 for every platform
// the fleet runs, and the Taskfile never builds it with go run.
func goreleaserPinned(t *testing.T, root string, mk []byte) {
	t.Helper()
	ty, err := os.ReadFile(filepath.Join(root, "tools.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, plat := range []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"} {
		if !regexp.MustCompile(`(?m)^\s+` + plat + `:\n\s+url: https://github\.com/goreleaser/goreleaser/releases/download/v\S+\n\s+archive: [0-9a-f]{64}\n\s+member: goreleaser\n\s+sha256: [0-9a-f]{64}$`).Match(ty) {
			t.Errorf("tools.yaml pins no GoReleaser for %s by sha256", plat)
		}
	}
	if regexp.MustCompile(`go run \S*goreleaser`).Match(mk) {
		t.Error("the Taskfile builds GoReleaser with go run, not the release tools.yaml pins")
	}
}
