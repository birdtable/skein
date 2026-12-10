package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// longRuns is the section of docs/releasing.md that names the runs made by
// hand.
const longRuns = "## Long-run checks, by hand"

// A command in backticks that starts with task, and the task it names.
var longRunCmd = regexp.MustCompile("`task ([a-z0-9][a-z0-9:_-]*)[^`]*`")

// The runs made by hand, the WebKit journeys, a shuffled suite, a
// flake hunt and a stress run, are written down where AGENTS.md points, each with a command
// that is a task of the Taskfile, so a renamed task or a
// raw go test line in their place is found here and not on the day a person
// needs the run.
//
// What it costs when this fails: the doc names a command that no longer
// runs, or a long run lives only as a line someone has to retype right.
func TestTheLongRunsAreTargets(t *testing.T) {
	t.Parallel()
	dir := root(t)
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	doc, task := read("docs/releasing.md"), read("Taskfile.yml")
	_, section, found := strings.Cut(doc, longRuns)
	if !found {
		t.Fatalf("docs/releasing.md has no %q section", longRuns)
	}
	if j := strings.Index(section, "\n## "); j >= 0 {
		section = section[:j]
	}
	if !strings.Contains(read("AGENTS.md"), "docs/releasing.md, \"Long-run checks, by hand\"") {
		t.Error("AGENTS.md does not point at docs/releasing.md's long runs")
	}
	named := map[string]bool{}
	for _, m := range longRunCmd.FindAllStringSubmatch(section, -1) {
		named[m[1]] = true
		if !regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(m[1]) + `:\s*$`).MatchString(task) {
			t.Errorf("%s names %q, and Taskfile.yml has no task %s", longRuns, m[0], m[1])
		}
	}
	for _, want := range []string{"e2e", "shuffle", "flake-hunt", "stress"} {
		if !named[want] {
			t.Errorf("%s names no `task %s`: each long run is written as its task", longRuns, want)
		}
	}
	if strings.Contains(section, "`go test ") || strings.Contains(section, "`SKEIN_TEST=all go test") {
		t.Errorf("%s writes a raw go test line: write the target that runs it", longRuns)
	}
}
