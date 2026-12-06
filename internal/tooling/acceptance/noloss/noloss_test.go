package noloss

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixture is the v0.2.1 state folder (#2796), made by scripts/legacy-fixture.
const fixture = "../testdata/legacy/v0.2.1/skein"

// upgradeMay are the files a correct upgrade adds in these tests: the
// index, a new day of the spool, and a new config record and its started
// line.
func upgradeMay() []string {
	return []string{"index.db", "acme/events/*.jsonl", "acme/agents/*/config/*"}
}

// copyFixture is a copy of the fixture under a folder of t's own.
func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(fixture, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(fixture, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// upgraded is a copy of the fixture as a correct upgrade leaves it:
// runs.jsonl appended to, a new spool day, the index, and a new config
// record its agent now starts on.
func upgraded(t *testing.T) string {
	t.Helper()
	dir := copyFixture(t)
	runs := filepath.Join(dir, "runs.jsonl")
	f, err := os.OpenFile(runs, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"schema":3,"at":"2026-01-02T00:00:00Z","project":"acme","action":"upgraded"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "index.db", "SQLite format 3\x00")
	write(t, dir, "acme/events/2026-01-02.jsonl", `{"v":1,"kind":"session.start"}`+"\n")
	write(t, dir, "acme/agents/hub/config/0123456789ab.json", `{"schema":1,"hash":"0123456789ab"}`)
	write(t, dir, "acme/agents/hub/config/started", "0123456789ab\n")
	return dir
}

func write(t *testing.T, dir, rel, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// No loss is a list a test can check: a correct upgrade of the v0.2.1 state
// folder gives an empty one, and each loss gives a difference that names
// its file: a line dropped from runs.jsonl, a spool file rewritten, a new
// file the upgrade may not create, a file gone, and a config record that no
// longer resolves.
//
// What it costs when this fails: an upgrade drops a ledger line or
// rewrites a day of events, and the claim that it lost nothing still holds.
func TestNoLossHelper(t *testing.T) {
	t.Parallel()
	before := copyFixture(t)
	for _, c := range []struct {
		name string
		edit func(after string)
		want string // a difference naming this, "" for none
	}{
		{"a correct upgrade", func(string) {}, ""},
		{"a dropped line", func(after string) {
			ls := strings.SplitAfter(read(t, after, "runs.jsonl"), "\n")
			write(t, after, "runs.jsonl", strings.Join(slices.Delete(ls, 1, 2), ""))
		}, "runs.jsonl: line 2 of 4 before is not line 2 after"},
		{"a rewritten line", func(after string) {
			write(t, after, "runs.jsonl", strings.Replace(read(t, after, "runs.jsonl"), `"action":"cloned"`, `"action":"cloned "`, 1))
		}, "runs.jsonl: line 1 of 4 before is not line 1 after"},
		{"a rewritten file", func(after string) {
			write(t, after, "acme/events/2026-01-01.jsonl", strings.Replace(read(t, after, "acme/events/2026-01-01.jsonl"), `"v":1`, `"v": 1`, 1))
		}, "acme/events/2026-01-01.jsonl: rewritten"},
		{"an unexpected new file", func(after string) {
			write(t, after, "acme/notes.txt", "x")
		}, "acme/notes.txt: a new file the upgrade may not create"},
		{"a file gone", func(after string) {
			if err := os.Remove(filepath.Join(after, "_machine", "events", "2026-01-01.jsonl")); err != nil {
				t.Fatal(err)
			}
		}, "_machine/events/2026-01-01.jsonl: gone"},
		{"a config record that does not resolve", func(after string) {
			write(t, after, "acme/agents/hub/config/started", "fedcba987654\n")
		}, `acme/agents/hub/config/started: names "fedcba987654"`},
		{"a config record not under its hash", func(after string) {
			write(t, after, "acme/agents/hub/config/0123456789ab.json", `{"hash":"ed4b1b17f3cb"}`)
		}, `config/0123456789ab.json: a config record whose hash is "ed4b1b17f3cb"`},
	} {
		after := upgraded(t)
		c.edit(after)
		diffs, err := Compare(before, after, upgradeMay())
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case c.want == "" && len(diffs) != 0:
			t.Errorf("%s: %d differences, want none:\n%s", c.name, len(diffs), strings.Join(diffs, "\n"))
		case c.want != "" && (len(diffs) != 1 || !strings.Contains(diffs[0], c.want)):
			t.Errorf("%s: the differences are\n%s\nwant one naming %q", c.name, strings.Join(diffs, "\n"), c.want)
		}
	}
}

// A day the upgrade closed and compressed is kept when its bytes are the
// same once gunzipped, and rewritten when they are not.
func TestNoLossReadsAClosedDay(t *testing.T) {
	t.Parallel()
	before := copyFixture(t)
	for _, c := range []struct {
		name, edit, want string
	}{
		{"the same bytes", "", ""},
		{"other bytes", "x", "acme/events/2026-01-01.jsonl.gz: rewritten when closed"},
	} {
		after := upgraded(t)
		day := filepath.Join(after, "acme", "events", "2026-01-01.jsonl")
		plain := read(t, after, "acme/events/2026-01-01.jsonl") + c.edit
		var gz bytes.Buffer
		w := gzip.NewWriter(&gz)
		if _, err := w.Write([]byte(plain)); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(day+".gz", gz.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(day); err != nil {
			t.Fatal(err)
		}
		diffs, err := Compare(before, after, upgradeMay())
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(diffs, "\n"); (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A folder that can't be read is an error, never an empty list.
func TestNoLossRefusesAnUnreadFolder(t *testing.T) {
	t.Parallel()
	if diffs, err := Compare(filepath.Join(t.TempDir(), "none"), copyFixture(t), nil); err == nil {
		t.Errorf("a missing folder compared as %v", diffs)
	}
}
