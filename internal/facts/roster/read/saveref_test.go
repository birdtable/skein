package read

import (
	"strings"
	"testing"
)

// save_ref is read from skein.toml with its line, and {agent} takes an
// agent's name; unset, nothing is saved to a ref; a ref git would refuse,
// or a value that is no string, is a finding at its line that says why,
// and the roster reads as not set.
//
// What it costs when this fails: a stand-down pushes an agent's work to a
// ref git refuses, and the save it was meant to keep is lost; or a roster
// that names none gets a save ref it never asked for.
func TestSaveRef(t *testing.T) {
	t.Parallel()
	s, finds, err := SaveRefOf("skein.toml", []byte("project = \"acme\"\nsave_ref = \"refs/skein/save/{agent}\"\n"))
	if err != nil || len(finds) != 0 || !s.Set || s.At.Line != 2 || s.At.Level != Project {
		t.Fatalf("a valid save_ref: %+v, %v, %v", s, finds, err)
	}
	if got := s.For("builder-2"); got != "refs/skein/save/builder-2" {
		t.Errorf("the save ref for builder-2 is %q", got)
	}
	if s, finds, err := SaveRefOf("skein.toml", []byte("project = \"acme\"\n")); err != nil || len(finds) != 0 || s.Set || s.For("hub") != "" {
		t.Errorf("no save_ref: %+v, %v, %v, want unset and no ref", s, finds, err)
	}
	for _, bad := range []string{
		`"refs/skein/save me/{agent}"`, // a space
		`"skein/save/{agent}"`,         // not under refs/
		`"refs/skein/../{agent}"`,
		`"refs/skein/save/{name}"`,
		`"refs/skein/save/"`,
		`"refs/skein//{agent}"`,
		`"refs/skein/.hidden/{agent}"`,
		`"refs/skein/save/{agent}.lock"`,
		`"refs/skein/save/x~1"`,
		`true`,
	} {
		s, finds, err := SaveRefOf("skein.toml", []byte("save_ref = "+bad+"\n"))
		if err != nil || s.Set || len(finds) != 1 || finds[0].At.Line != 1 || !strings.HasPrefix(finds[0].Text, "save_ref:") {
			t.Errorf("save_ref = %s: %+v, %v, %v, want one finding at line 1 and no ref", bad, s, finds, err)
		}
	}
}
