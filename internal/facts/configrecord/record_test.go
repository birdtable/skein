package configrecord

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

const version2 = "1f0e2d3c4b5a6978"

// stage copies a fixture into a fresh config folder under name.
func stage(t *testing.T, fixture, name string) (string, []byte) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, b
}

// A schema-2 configuration reads back with its parts and its three ids, and
// kept again, its parts handed over in another order, is the same file byte
// for byte.
//
// What it costs when this fails: one configuration version is two files that
// differ, so a before-and-after comparison sees a change where there
// was none, or a start's version loses the parts that say what it was.
func TestConfigKeepsItsPartsInOneOrder(t *testing.T) {
	t.Parallel()
	dir, want := stage(t, "v2-record.json", version2)
	c, err := Stored(dir, version2)
	if err != nil {
		t.Fatal(err)
	}
	if c.Schema != Schema2 || c.ID != version2 || c.RosterVersion != "a1b2c3d4e5f60718" || c.TemplateVersion != "0f1e2d3c4b5a6987" ||
		c.RosterCommit != "9fceb02d0ae598e95dc970b74767f19372d61af8" {
		t.Fatalf("read %d %s roster %s template %s commit %s", c.Schema, c.ID, c.RosterVersion, c.TemplateVersion, c.RosterCommit)
	}
	if len(c.Parts) != 9 || c.Parts[0].Kind != "config" || c.Parts[8].Kind != "template" {
		t.Fatalf("parts %+v", c.Parts)
	}

	shuffled := c
	shuffled.Parts = slices.Clone(c.Parts)
	slices.Reverse(shuffled.Parts)
	shuffled.Parts[0], shuffled.Parts[4] = shuffled.Parts[4], shuffled.Parts[0]
	out := t.TempDir()
	if err := Keep(out, shuffled); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, version2+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("kept in another order:\n%s\nwant:\n%s", got, want)
	}
	again, err := Stored(out, version2)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(again.Parts, c.Parts) {
		t.Fatalf("parts read back as %+v", again.Parts)
	}
}

// A file whose name, schema or contents disagree is refused by name, never
// read as another kind.
func TestConfigRefusesWhatDisagrees(t *testing.T) {
	t.Parallel()
	v1, _ := stage(t, "v1-record.json", version2)
	hash, _ := stage(t, "v1-record.json", "0123456789ab")
	_, raw := stage(t, "v2-record.json", version2)
	other, _ := stage(t, "v2-record.json", "aaaaaaaaaaaaaaaa")
	empty := t.TempDir()
	noParts := bytes.Replace(raw, []byte(`"parts"`), []byte(`"xparts"`), 1)
	if err := os.WriteFile(filepath.Join(empty, version2+".json"), noParts, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, dir, id, want string }{
		{"schema 1 under a version", v1, version2, "is schema 1, and this build reads 2"},
		{"a 12-hex config hash", hash, "0123456789ab", "is not a config version"},
		{"another version inside", other, "aaaaaaaaaaaaaaaa", "holds version"},
		{"no parts", empty, version2, "without its parts"},
		{"not an id", empty, "../started", "is not a config version"},
	} {
		if _, err := Stored(tc.dir, tc.id); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
	if err := Keep(t.TempDir(), Config{ID: version2, Effective: json.RawMessage(`{}`)}); err == nil {
		t.Error("kept a version without its parts")
	}
}

// A kept version says its roster's commit: a full object name, uncommitted
// or unread, and never "", which Keep refuses; a file kept before versions
// named their commit still reads, with "".
//
// What it costs when this fails: a version whose roster commit was not read
// reads as one with no commit to ask about, and the reviewed-change check
// (#1983) passes a roster no one approved.
func TestAKeptVersionSaysItsRosterCommit(t *testing.T) {
	t.Parallel()
	dir, raw := stage(t, "v2-record.json", version2)
	c, err := Stored(dir, version2)
	if err != nil {
		t.Fatal(err)
	}
	for _, rc := range []string{Unread, Uncommitted, strings.Repeat("ab", 20), strings.Repeat("cd", 32)} {
		c.RosterCommit = rc
		out := isolate.TempDir(t)
		if err := Keep(out, c); err != nil {
			t.Errorf("Keep with %q: %v", rc, err)
			continue
		}
		if back, err := Stored(out, version2); err != nil || back.RosterCommit != rc {
			t.Errorf("kept %q, read back %q (%v)", rc, back.RosterCommit, err)
		}
	}
	for _, rc := range []string{"", "HEAD", "9fceb02", strings.Repeat("AB", 20)} {
		c.RosterCommit = rc
		if err := Keep(isolate.TempDir(t), c); err == nil {
			t.Errorf("kept a roster commit of %q", rc)
		}
	}

	before := isolate.TempDir(t)
	old := bytes.Replace(raw, []byte(`  "rosterCommit": "9fceb02d0ae598e95dc970b74767f19372d61af8",`+"\n"), nil, 1)
	if bytes.Equal(old, raw) {
		t.Fatal("the fixture holds no rosterCommit line to take out")
	}
	if err := os.WriteFile(filepath.Join(before, version2+".json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if back, err := Stored(before, version2); err != nil || back.RosterCommit != "" {
		t.Errorf("a version kept before its commit was named: %q, %v", back.RosterCommit, err)
	}
}
