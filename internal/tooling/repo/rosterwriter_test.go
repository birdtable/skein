package repo

// One writer per file: a roster's files, skein.toml and what is under kinds/ and agents/ beside
// it, are written by facts/roster/edit alone (Save and Create), which keeps every byte it was not
// asked to change. skein agent rename moves an agent's files whole, which is no write.

import (
	"slices"
	"strings"
	"testing"
)

// rosterScan finds a write of a roster's file: by the names its path goes by in the commands
// (their File option, a plan's Toml) and the folders' and the file's own.
func rosterScan() writeScan {
	return writeScan{
		names:   []string{"FileName", "KindsDir", "AgentsDir", "File", "Toml", "kindFile", "agentFile"},
		literal: func(s string) bool { return strings.Contains(s, "skein.toml") || s == "kinds" || s == "agents" },
		calls:   writeCalls(nil),
	}
}

// What it costs when this fails: a command writes the roster its own way, and a comment, an order
// or a file's mode a person chose is lost where the one editor keeps it.
func TestOnlyEditWritesTheRoster(t *testing.T) {
	t.Parallel()
	for _, h := range rosterScan().tree(t, "internal/tooling/", "internal/facts/roster/edit/") {
		t.Errorf("%s writes a roster's file: use edit.Save, or edit.Create for a new one (internal/facts/roster/edit)", h)
	}
}

// The scan finds a write by the command's option, a kind's or an agent's folder, a variable and a
// package under another name, and leaves the one editor's calls, a read and another file alone.
func TestTheRosterScanFindsAWrite(t *testing.T) {
	t.Parallel()
	src := []byte(`package x

import (
	"os"
	fwrite "github.com/birdtable/go-files/write"
)

func option(o Options) { _ = fwrite.File(o.File, nil, fwrite.KeepMode()) }
func viaVar() {
	p := filepath.Join(dir, formation.FileName)
	_ = os.WriteFile(p, nil, 0o600)
}
func kind(name string) { _ = starterfile.WriteNew(filepath.Join(dir, "kinds", name+".toml"), nil) }
func agent(name string) { _, _ = os.Create(filepath.Join(dir, formation.AgentsDir, name+".toml")) }
func editor(o Options) { _ = edit.Save(o.File, nil) }
func reads(o Options) { _, _ = os.ReadFile(o.File) }
func other() { _ = fwrite.File(filepath.Join(dir, "machine.md"), nil) }
func field() {
	l := line{File: "docs/runs"}
	_ = fwrite.File(l.path(), []byte(l.File))
}
`)
	got, err := rosterScan().file("x.go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"x.go:8: write.File", "x.go:11: os.WriteFile", "x.go:13: starterfile.WriteNew", "x.go:14: os.Create"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
