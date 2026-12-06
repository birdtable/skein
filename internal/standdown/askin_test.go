package standdown

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A caller asks under a state folder it is given, with no process environment to set, so the
// test runs in parallel: the request lands under that folder, Read finds it there, another
// folder holds none, and asking again keeps the one request.
//
// What it costs when this fails: Ask reads the machine's own state folder, and a test that
// calls it writes into a real person's stand-down files, or needs t.Setenv, which panics under
// t.Parallel.
func TestAskAsksUnderTheFolderItIsGiven(t *testing.T) {
	t.Parallel()
	state, other := t.TempDir(), t.TempDir()
	now := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	r, err := Ask(paths.Dirs{State: state}, "acme", "builder", "s-1", "operator", now)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Path(paths.Dirs{State: state}, "acme", "builder")
	if err != nil || !strings.HasPrefix(p, state+string(filepath.Separator)) {
		t.Errorf("path %q under %q: %v", p, state, err)
	}
	got, err := Read(paths.Dirs{State: state}, "acme", "builder")
	if err != nil || got.Nonce != r.Nonce || got.By != "operator" {
		t.Errorf("read %+v: %v, asked %+v", got, err, r)
	}
	if _, err := Read(paths.Dirs{State: other}, "acme", "builder"); !errors.Is(err, ErrNone) {
		t.Errorf("another folder holds a request: %v", err)
	}
	again, err := Ask(paths.Dirs{State: state}, "acme", "builder", "s-1", "hub", now.Add(time.Minute))
	if err != nil || again.Nonce != r.Nonce || again.By != "operator" {
		t.Errorf("asked twice: %+v %v", again, err)
	}
}
