package configrecord

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const version2 = "1f0e2d3c4b5a6978"

// fixture is a record from testdata.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// compact is b with no space between its tokens, as Encode writes it.
func compact(t *testing.T, b []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, b); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A schema-2 configuration reads back with its parts and its three ids, and
// encoded again, its parts handed over in another order, is the same record
// byte for byte.
//
// What it costs when this fails: one configuration version is two records that
// differ, so a before-and-after comparison sees a change where there
// was none, or a start's version loses the parts that say what it was.
func TestConfigKeepsItsPartsInOneOrder(t *testing.T) {
	t.Parallel()
	raw := fixture(t, "v2-record.json")
	c, err := Decode(version2, raw)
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
	got, err := Encode(shuffled)
	if err != nil {
		t.Fatal(err)
	}
	if want := compact(t, raw); !bytes.Equal(got, want) {
		t.Fatalf("encoded in another order:\n%s\nwant:\n%s", got, want)
	}
	again, err := Decode(version2, got)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(again.Parts, c.Parts) {
		t.Fatalf("parts read back as %+v", again.Parts)
	}
}

// A record whose id, schema or contents disagree is refused by name, never
// read as another kind.
func TestConfigRefusesWhatDisagrees(t *testing.T) {
	t.Parallel()
	v1, raw := fixture(t, "v1-record.json"), fixture(t, "v2-record.json")
	noParts := bytes.Replace(raw, []byte(`"parts"`), []byte(`"xparts"`), 1)
	for _, tc := range []struct {
		name, id string
		b        []byte
		want     string
	}{
		{"schema 1 under a version", version2, v1, "is schema 1, and this build reads 2"},
		{"a 12-hex config hash", "0123456789ab", v1, "is not a config version"},
		{"another version inside", "aaaaaaaaaaaaaaaa", raw, "holds version"},
		{"no parts", version2, noParts, "without its parts"},
		{"not an id", "../started", noParts, "is not a config version"},
	} {
		if _, err := Decode(tc.id, tc.b); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
	if _, err := Encode(Config{ID: version2, Effective: json.RawMessage(`{}`)}); err == nil {
		t.Error("encoded a version without its parts")
	}
}

// A kept version says its roster's commit: a full object name, uncommitted
// or unread, and never "", which Encode refuses; a record kept before
// versions named their commit still reads, with "".
//
// What it costs when this fails: a version whose roster commit was not read
// reads as one with no commit to ask about, and the reviewed-change check
// (#1983) passes a roster no one approved.
func TestAKeptVersionSaysItsRosterCommit(t *testing.T) {
	t.Parallel()
	raw := fixture(t, "v2-record.json")
	c, err := Decode(version2, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, rc := range []string{Unread, Uncommitted, strings.Repeat("ab", 20), strings.Repeat("cd", 32)} {
		c.RosterCommit = rc
		b, err := Encode(c)
		if err != nil {
			t.Errorf("Encode with %q: %v", rc, err)
			continue
		}
		if back, err := Decode(version2, b); err != nil || back.RosterCommit != rc {
			t.Errorf("kept %q, read back %q (%v)", rc, back.RosterCommit, err)
		}
	}
	for _, rc := range []string{"", "HEAD", "9fceb02", strings.Repeat("AB", 20)} {
		c.RosterCommit = rc
		if _, err := Encode(c); err == nil {
			t.Errorf("kept a roster commit of %q", rc)
		}
	}

	old := bytes.Replace(raw, []byte(`  "rosterCommit": "9fceb02d0ae598e95dc970b74767f19372d61af8",`+"\n"), nil, 1)
	if bytes.Equal(old, raw) {
		t.Fatal("the fixture holds no rosterCommit line to take out")
	}
	if back, err := Decode(version2, old); err != nil || back.RosterCommit != "" {
		t.Errorf("a version kept before its commit was named: %q, %v", back.RosterCommit, err)
	}
}
