package cmd

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/standdown"
)

// retiring is the fake launcher with something to retire, as Superset's
// workspace is: each Retire it was asked, refusing an unsettled one as a
// Retirer does.
type retiring struct {
	*fakelauncher.Launcher
	mu      sync.Mutex
	retired []spec.Settled
}

func (r *retiring) Retire(_ context.Context, _ string, _ spec.Handle, s spec.Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.retired = append(r.retired, s)
	return nil
}

const oneBuilder = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`

// Retire's proof (#595) from its one caller: a clean stop hands it
// the stop's own R3 reading of the tree, nothing changed and nothing
// unpushed, and the stand-down; a session that ends during the wait, a
// crash or a close by hand, did not stand down, and what its launcher made
// is kept.
//
// What it costs when this fails: a crashed agent's workspace is archived on
// a proof nobody read, or the proof is a literal that no stop can fail.
func TestOnlyACleanStandDownRetiresWhatTheLauncherMade(t *testing.T) {
	p := newProject(t, oneBuilder)
	r := &retiring{Launcher: p.fake}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return r, nil })
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	dryRun(t, false)

	tellNextRequest("acme", "builder")
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != 0 || len(r.retired) != 1 {
		t.Fatalf("a clean stop: exit %d, retired %+v\n%s", code, r.retired, out)
	}
	if s := r.retired[0]; s.Dirty == nil || *s.Dirty != 0 || s.Unpushed == nil || *s.Unpushed != 0 || !s.StoodDown || s.Agent != "builder" {
		t.Errorf("the proof is not the stop's reading: %+v", s)
	}

	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	ended := endOnRequest(p, "acme", "builder")
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	<-ended
	if len(r.retired) != 1 {
		t.Fatalf("a session that ended during the wait was retired: %+v\n%s", r.retired, out)
	}
	if code != 0 || !strings.Contains(out, "builder's workspace is left") || !strings.Contains(out, "not stood down") {
		t.Errorf("the stop of a session that ended: exit %d\n%s", code, out)
	}
}

// endOnRequest ends name's session, undelivered, once the next stand-down
// request is written: a crash during the stop's wait.
func endOnRequest(p *project, project, name string) <-chan struct{} {
	d, _ := testDirs()                         // folders not read find no request, and the stop times out naming it
	old, _ := standdown.Read(d, project, name) // none is a request with no nonce
	done := make(chan struct{})
	go func() {
		defer close(done)
		for end := time.Now().Add(settleWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if r, err := standdown.Read(d, project, name); err == nil && r.Nonce != old.Nonce {
				p.fake.Exit(project, name, 1)
				return
			}
		}
	}()
	return done
}
