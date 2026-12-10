package repo

import (
	"strings"
	"testing"
)

// The candidate build docs/releasing.md names is one task that builds both
// programs a release carries, from any clone, stamped with the version given
// on the command line: skein with the page, skein-engine with cgo, into one
// folder, each then saying its version. The stamp's VERSION is a template,
// so the command line's wins over git's.
//
// What it costs when this fails: a person types the documented command and
// gets nothing built, a build stamped with git's version and not theirs, or
// a skein-engine that can't say which build it is.
func TestTheCandidateBuildIsTheCommandTheDocsName(t *testing.T) {
	t.Parallel()
	const typed = "    task candidate VERSION=v0.4.1-rc.1\n"
	if doc := readRepoFile(t, "docs/releasing.md"); !strings.Contains(doc, typed) {
		t.Errorf("docs/releasing.md does not give the command a person types: %q", strings.TrimSpace(typed))
	}
	tf := readRepoFile(t, "Taskfile.yml")
	at := strings.Index(tf, "\n  candidate:\n")
	if at < 0 {
		t.Fatal("the Taskfile has no candidate task")
	}
	task := tf[at+1:]
	if end := strings.Index(task, "\n\n"); end > 0 {
		task = task[:end]
	}
	for _, want := range []string{
		"    desc: ",                    // task --list shows it
		"deps: [release-page]",          // the page built from its lock, outside any tier
		"vars: *page",                   // the stamp's VERSION and COMMIT
		"-overlay {{shellQuote .PAGE}}", // skein carries the page
		`-X main.version={{.VERSION}} -X main.commit={{.COMMIT}}`,
		"CGO_ENABLED=1 ",                 // skein-engine's databases are DuckDB's
		"/skein{{exeExt}} ./cmd/skein\n", // both programs, into one folder
		"/skein-engine{{exeExt}} ./cmd/skein-engine\n",
		"/skein{{exeExt}} version'", // each says what it was stamped
		"/skein-engine{{exeExt}} --version'",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("the candidate task lacks %q:\n%s", want, task)
		}
	}
	if strings.Contains(task, "task: member") {
		t.Errorf("the candidate task runs as a member, which a branch's clone skips:\n%s", task)
	}
	if want := "  VERSION: '{{if .VERSION}}{{.VERSION}}{{else}}{{.DESCRIBED}}{{end}}'\n"; !strings.Contains(tf, want) {
		t.Errorf("the page's VERSION is not %q: a VERSION typed on the command line would lose to git's", strings.TrimSpace(want))
	}
}
