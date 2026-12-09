package transcript

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A session's permission mode is read off its own transcript in its
// agent's folders: the newest prompt line's, never a sidechain's. A
// session with no id, none of its transcript, or a transcript that names
// no mode says why, never a guess. The folders are each home's for the
// agent's folder and the bound transcript's.
//
// What it costs when this fails: plan says an adopted lead runs in a mode
// it does not, and the cross-session warning it gives is the wrong one.
func TestASessionsModeIsReadOffItsOwnTranscript(t *testing.T) {
	t.Parallel()
	home, dir := isolate.TempDir(t), "/acme/agents/hub"
	folder := Dir(home, dir)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	lines := `{"type":"user","timestamp":"2026-10-21T12:59:00Z","permissionMode":"acceptEdits","message":{"role":"user","content":"go"}}` + "\n" +
		`{"type":"user","timestamp":"2026-10-21T13:01:00Z","isSidechain":true,"permissionMode":"plan","message":{"role":"user","content":"sub"}}` + "\n"
	for name, body := range map[string]string{"s1.jsonl": lines, "s2.jsonl": `{"type":"user","timestamp":"2026-10-21T12:59:00Z","message":{"role":"user","content":"go"}}` + "\n"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bound := filepath.Join(isolate.TempDir(t), "s9.jsonl")
	dirs := Folders([]string{home}, dir, bound)
	if !slices.Equal(dirs, []string{folder, filepath.Dir(bound)}) {
		t.Errorf("folders %v, want the home's and the bound transcript's", dirs)
	}
	for session, want := range map[string][2]string{
		"s1": {"acceptEdits", ""},
		"s2": {"", "its transcript names no permission mode"},
		"s3": {"", "no transcript of session s3"},
		"":   {"", "no session id"},
	} {
		if mode, unread := Mode(dirs, session); mode != want[0] || unread != want[1] {
			t.Errorf("%q: %q, %q; want %q, %q", session, mode, unread, want[0], want[1])
		}
	}
}
