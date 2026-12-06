//go:build unix

package binding

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A binding that is a link, or a pipe, is refused, never
// followed and never waited on; skein writes a plain file there itself.
//
// What it costs when this fails: an agent that can reach its own folder
// points its binding at another session's, and skein stops or resumes the
// wrong one; or a pipe there stops status for good.
func TestABindingThatIsALinkOrAPipeIsRefused(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	pid := 4101
	if err := Write(d, Binding{Project: "acme", Agent: "hub", SessionID: "s-1", PID: &pid, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	path, _ := paths.BindingIn(d.State, "acme", "hub")
	other := filepath.Join(t.TempDir(), "session.json")
	if err := os.Rename(path, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if b, err := Read(d, "acme", "hub"); err == nil || errors.Is(err, ErrNone) {
		t.Errorf("a binding that is a link was read: %+v, %v", b, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := Read(d, "acme", "hub"); done <- err }()
	select {
	case err := <-done:
		if err == nil || errors.Is(err, ErrNone) {
			t.Errorf("a binding that is a pipe: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read waited on a pipe")
	}
}
