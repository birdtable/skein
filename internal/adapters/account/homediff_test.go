package account

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/account/cswap"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A home is counted for the subagents and hook events it holds, and
// compared with the default's by count and name alone. A home with none says
// what the default has; a default with none says nothing; a home it could
// not read says so, and is never 0.
//
// What it costs when this fails: a licence's missing subagents go unsaid, or
// a home that was not read is reported as empty.
func TestAHomeIsComparedWithTheDefaultByCountsAlone(t *testing.T) {
	t.Parallel()
	def, work := t.TempDir(), t.TempDir()
	put(t, filepath.Join(def, "agents", "scout.md"), "made up")
	put(t, filepath.Join(def, "agents", "writer.md"), "made up")
	put(t, filepath.Join(def, "settings.json"), `{"hooks":{"Stop":[],"PreToolUse":[],"SessionStart":[]}}`)
	d, w := ReadFeatures(def), ReadFeatures(work)
	if d.Agents != 2 || d.Hooks != 3 || w.Agents != 0 || w.Hooks != 0 {
		t.Fatalf("default %+v, work %+v", d, w)
	}
	got := strings.Join(Differs("work", d, w), "\n")
	for _, want := range []string{"the work home has no agents/ (the default has 2)", "the work home has no hooks in settings.json (the default has 3)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := Differs("work", w, d); len(n) != 0 {
		t.Errorf("a default with none, compared: %v", n)
	}

	put(t, filepath.Join(work, "settings.json"), "{not json")
	w = ReadFeatures(work)
	if w.HooksUnread == "" || w.Hooks != 0 {
		t.Fatalf("a settings.json that is not JSON: %+v", w)
	}
	got = strings.Join(Differs("work", d, w), "\n")
	if !strings.Contains(got, "hooks were not read") || strings.Contains(got, "no hooks") {
		t.Errorf("an unread file:\n%s", got)
	}
}

// The policy file is found by its name and never opened: skein opens no credential.
func TestThePolicyFileIsFoundAndNotOpened(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if has, un := HasPolicy(dir); has || un != "" {
		t.Errorf("an empty home: %v %q", has, un)
	}
	put(t, filepath.Join(dir, PolicyFile), "{")
	if has, un := HasPolicy(dir); !has || un != "" {
		t.Errorf("a home with the file: %v %q", has, un)
	}
}

// A home whose subagents folder is a file, or that is itself one, says its
// subagents were not read, on every system, and never that it has none.
//
// What it costs when this fails: on Windows a home that can't be read is said
// to have no subagents (R5).
func TestAFileWhereTheSubagentsFolderGoesIsUnread(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	if f := ReadFeatures(home); f.AgentsUnread != "" || f.Agents != 0 {
		t.Errorf("no subagents folder: %+v", f)
	}
	file := filepath.Join(home, "agents")
	put(t, file, "not a folder")
	for _, at := range []string{home, file} {
		if f := ReadFeatures(at); f.AgentsUnread == "" || f.Agents != 0 {
			t.Errorf("%s: %+v, want its subagents unread", at, f)
		}
	}
}

// Where cswap's profiles folder is a file, or lies below one, its homes are
// one entry that says they were not read, on every system; where it is
// missing there are none.
//
// What it costs when this fails: on Windows the homes of every other account
// go unlisted, with nothing said (R5).
func TestAFileWhereTheProfilesFolderGoesIsUnread(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	unread := func(at string) (n int) {
		for _, h := range Discover(paths.Dirs{}, Report{Dir: at}, nil, spec.Home{}) {
			if h.Source == FromCswap && h.Err != nil {
				n++
			}
		}
		return n
	}
	if n := unread(dir); n != 0 {
		t.Errorf("no profiles folder: %d unread", n)
	}
	file := filepath.Join(dir, cswap.SessionsDir)
	put(t, file, "not a folder")
	for _, at := range []string{dir, file} {
		if n := unread(at); n != 1 {
			t.Errorf("%s: %d unread, want 1", at, n)
		}
	}
}
