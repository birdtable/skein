package repo

import (
	"strings"
	"testing"
)

// The candidate build docs/releasing.md names is one task that builds the
// three programs a release carries, from any clone, stamped with the version
// given on the command line: skein and skein-engine without cgo, and skein-database
// with it, into one folder, each then saying its version. The stamp's VERSION is a template,
// so the command line's wins over git's.
//
// What it costs when this fails: a person types the documented command and
// gets nothing built, a build stamped with git's version and not theirs, or
// a skein-engine or skein-database that can't say which build it is.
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
		"    desc: ",   // task --list shows it
		"vars: *build", // the stamp's VERSION and COMMIT
		`-X main.version={{.VERSION}} -X main.commit={{.COMMIT}}`,
		"/skein{{exeExt}} ./cmd/skein\n", // the three programs, into one folder
		"/skein{{exeExt}} version'",      // each says what it was stamped
		"/skein-engine{{exeExt}} --version'",
		"/skein-database{{exeExt}} --version'",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("the candidate task lacks %q:\n%s", want, task)
		}
	}
	for program, cgo := range map[string]string{"skein-engine": "CGO_ENABLED=0 ", "skein-database": "CGO_ENABLED=1 "} { // DuckDB's is the databases' own
		before, _, built := strings.Cut(task, "/"+program+"{{exeExt}} ./cmd/"+program+"\n")
		if at := strings.LastIndex(before, "CGO_ENABLED="); !built || at < 0 || !strings.HasPrefix(before[at:], cgo) {
			t.Errorf("the candidate task does not build %s with %s:\n%s", program, strings.TrimSpace(cgo), task)
		}
	}
	if strings.Contains(task, "task: member") {
		t.Errorf("the candidate task runs as a member, which a branch's clone skips:\n%s", task)
	}
	if want := "  VERSION: '{{if .VERSION}}{{.VERSION}}{{else}}{{.DESCRIBED}}{{end}}'\n"; !strings.Contains(tf, want) {
		t.Errorf("the build's VERSION is not %q: a VERSION typed on the command line would lose to git's", strings.TrimSpace(want))
	}
}
