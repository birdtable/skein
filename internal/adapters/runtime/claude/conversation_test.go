package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A conversation is there when its transcript is in any home, at the
// folder as written or with its links followed; absent only when every
// place said no such file; and unread when a place could not be looked in.
func TestAConversationIsItsTranscript(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "hub")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	homes := []Home{{Label: "default", Dir: a, Default: true}, {Label: "work", Dir: b}}
	put := func(home, cwd, id string) {
		p := transcript.Path(home, cwd, id)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(b, link, "s-written")
	resolved, _ := filepath.EvalSymlinks(link)
	put(a, resolved, "s-resolved")
	elsewhere := filepath.Join(t.TempDir(), "x.jsonl")
	_ = os.WriteFile(elsewhere, nil, 0o600)
	for _, c := range []struct {
		id, cwd string
		also    []string
		homes   []Home
		want    spec.Tri
	}{
		{"s-written", link, nil, homes, spec.Yes},
		{"s-resolved", link, nil, homes, spec.Yes},
		{"s-bound", link, []string{elsewhere}, homes, spec.Yes},
		{"s-never", link, nil, homes, spec.No},
		{"s-never", "", nil, homes, spec.Unread},
		{"s-never", link, nil, nil, spec.Unread},
	} {
		if got := Conversation(c.homes, c.cwd, c.id, c.also...); got != c.want {
			t.Errorf("%s in %q over %d homes: %v, want %v", c.id, c.cwd, len(c.homes), got, c.want)
		}
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder whatever its mode")
	}
	shut := filepath.Join(b, "projects")
	if err := os.Chmod(shut, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(shut, 0o700) //nolint:errcheck,gosec // the temp folder's cleanup
	if got := Conversation(homes, link, "s-never"); got != spec.Unread {
		t.Errorf("a home that cannot be looked in: %v, want unread", got)
	}
}

// ConversationIn looks in one home only: a transcript in another
// home is not there, and a label no home has is unread.
func TestConversationInLooksInOneHome(t *testing.T) {
	a, b, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	tx := transcript.Path(a, cwd, "s-1")
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tx, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	homes := []Home{{Label: "one", Dir: a}, {Label: "two", Dir: b}}
	for label, want := range map[string]spec.Tri{"": spec.Yes, "one": spec.Yes, "two": spec.No, "gone": spec.Unread} {
		if got := ConversationIn(homes, label, cwd, "s-1"); got != want {
			t.Errorf("home %q: %v, want %v", label, got, want)
		}
	}
}
