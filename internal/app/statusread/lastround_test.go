package statusread

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Status says when the fleet's last round finished, nothing when none has,
// and what it could not read when the file does not read.
//
// What it costs when this fails: a worker hung in a round looks the same
// as one waiting for its next trigger.
func TestStatusSaysTheFleetsLastRound(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if stamp, unread := LastRound(d, "acme", nil); stamp != "" || len(unread) != 0 {
		t.Errorf("none yet: %q, %q", stamp, unread)
	}
	if err := os.MkdirAll(filepath.Join(d.State, "acme"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(d.State, "acme", "last-round")
	if err := os.WriteFile(file, []byte("2026-12-09T23:45:01Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if stamp, unread := LastRound(d, "acme", nil); stamp != "2026-12-09T23:45:01Z" || len(unread) != 0 {
		t.Errorf("finished: %q, %q", stamp, unread)
	}
	if err := os.WriteFile(file, []byte("soon\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if stamp, unread := LastRound(d, "acme", []string{"a home"}); stamp != "" || len(unread) != 2 || unread[1][:16] != "the last round: " {
		t.Errorf("unread: %q, %q", stamp, unread)
	}
}
