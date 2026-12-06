package ledger

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// #3862: Read keeps its last parse while the log is the same file at the
// same size and time, and parses again once it is not: an append is read
// at once, and so is a log replaced by another of the same size. A caller
// that changes what it was handed changes nothing the next Read returns.
//
// What it costs when this fails: a plan reads the ledger as it was before
// its own start line, and starts the agent twice.
func TestReadParsesAgainOnceTheLogChanges(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	p, err := Path(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	line := func(project, agent string) string {
		return `{"schema":2,"at":"2026-12-03T09:00:00Z","project":"` + project + `","agent":"` + agent + `","action":"started","reason":"r"}` + "\n"
	}
	if err := os.WriteFile(p, []byte(line("acme", "hub")+line("tidy", "lead")), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err := Read(d, "acme")
	if err != nil || len(got) != 1 || got[0].Agent != "hub" {
		t.Fatalf("first read: %v %+v", err, got)
	}
	got[0].Agent = "changed by the caller"
	if again, _, _ := Read(d, "acme"); len(again) != 1 || again[0].Agent != "hub" {
		t.Errorf("a second read handed back what the caller changed: %+v", again)
	}
	if all, _, _ := Read(d, ""); len(all) != 2 {
		t.Errorf("every project's lines from the kept parse: %+v", all)
	}

	if err := Append(d, Line{Project: "acme", Agent: "builder-2", Action: Started, Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	if got, _, err := Read(d, "acme"); err != nil || len(got) != 2 || got[1].Agent != "builder-2" {
		t.Errorf("after an append: %v %+v", err, got)
	}

	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	// another file of the same size and time put in its place
	other := []byte(line("acme", "aaa") + string(b[len(line("acme", "aaa")):]))
	tmp := p + ".new"
	if err := os.WriteFile(tmp, other, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	if got, _, err := Read(d, "acme"); err != nil || len(got) == 0 || got[0].Agent != "aaa" {
		t.Errorf("a log replaced by one of the same size and time read as the old one: %v %+v", err, got)
	}
}
