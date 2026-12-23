package edit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: config set rewrites a kind's file a
// person wrote by hand, and their comments and order are gone, or it writes
// a value check would refuse, in words of its own.
func TestSetKey(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	roster := filepath.Join(dir, "skein.toml")
	src, err := os.ReadFile(filepath.Join("testdata", "kind-commented.toml"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "kinds", "builder.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path) // 0600, or what the system calls it
	if err != nil {
		t.Fatal(err)
	}

	c, err := SetKey(roster, read.Kind, "builder", "model", "opus", domainroster.CheckSetting)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "kind-commented.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the file after setting model:\n%s\nwant (%s):\n%s", got, golden, want)
	}
	if c.Path != path || !bytes.Equal(c.Before, src) || !bytes.Equal(c.After, got) {
		t.Errorf("change %s, before %d bytes, after %d bytes: want %s, the file before and after", c.Path, len(c.Before), len(c.After), path)
	}
	if st, err := os.Stat(path); err != nil {
		t.Errorf("the file's mode after the write: %v", err)
	} else if st.Mode() != before.Mode() {
		t.Errorf("the file's mode after the write: %v, want %v kept", st.Mode(), before.Mode())
	}

	// A value the key table refuses is refused in its words, and nothing
	// is written.
	_, err = SetKey(roster, read.Kind, "builder", "effort", "loud", domainroster.CheckSetting)
	var r *Refused
	if !errors.As(err, &r) || r.Key != "effort" || r.Reason != domainroster.CheckSetting("effort", "loud") || r.Reason == "" {
		t.Errorf("effort = loud: %v, want refused with the key table's reason %q", err, domainroster.CheckSetting("effort", "loud"))
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, want) {
		t.Errorf("a refused value changed the file:\n%s", after)
	}

	// A key the file does not hold is added, and an agent with no file of
	// its own gets one.
	c, err = SetKey(roster, read.Agent, "builder-2", "model", "opus", domainroster.CheckSetting)
	if err != nil {
		t.Fatal(err)
	}
	if c.Before != nil || c.Path != filepath.Join(dir, "agents", "builder-2.toml") {
		t.Errorf("a new agent file: before %q at %s", c.Before, c.Path)
	}
	if b, _ := os.ReadFile(c.Path); string(b) != "model = \"opus\"\n" {
		t.Errorf("a new agent file holds %q, want model = \"opus\"", b)
	}

	for _, bad := range []struct{ level, name string }{{read.Project, "builder"}, {read.Kind, "../builder"}, {read.Agent, ""}} {
		if _, err := SetKey(roster, bad.level, bad.name, "model", "opus", domainroster.CheckSetting); err == nil {
			t.Errorf("%s %q: set, want refused", bad.level, bad.name)
		}
	}
}
