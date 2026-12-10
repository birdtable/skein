package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The seen file keeps what was shown of each fleet, and an unreadable one
// reads as nothing shown: every warning new, never a crash.
//
// What it costs when this fails: a damaged file takes the app down, or a mark
// is lost and the same warning is new on every visit.
func TestSeenWarningsKeepWhatWasShownAndReadFailOpen(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "app", "seen-warnings.json")
	s := &fileSeen{path: path}
	if got := s.Seen("acme"); len(got) != 0 {
		t.Fatalf("with no file acme has shown %v", got)
	}
	if err := s.Mark("acme", []string{"b", "a", "a"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Seen("acme"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("acme's shown warnings are %v, not a and b", got)
	}
	if got := s.Seen("shop"); len(got) != 0 {
		t.Errorf("shop has shown %v from acme's mark", got)
	}
	if err := os.WriteFile(path, []byte("no tab here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.Seen("acme"); len(got) != 0 {
		t.Errorf("a damaged file reads as %v, not nothing shown", got)
	}
}
