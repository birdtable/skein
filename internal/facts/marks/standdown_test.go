package marks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The delivery: a request names its session, the wake tells that
// session once per nonce and never another, the Stop block tells it once
// more on its own mark, an unreadable request tells nothing, and
// asking again for the same session keeps the one request.
//
// What it costs when this fails: a stand-down that wakes the wrong agent,
// or one that blocks every stop of a session forever.
func TestARequestIsDeliveredOnceToItsOwnSession(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	if _, err := Read(dirs, "acme", "builder"); !errors.Is(err, ErrNone) {
		t.Fatalf("%v", err)
	}
	r, err := Ask(t.Context(), dirs, "acme", "builder", Request{Session: "s-1", By: "operator", Asked: now})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := Ask(t.Context(), dirs, "acme", "builder", Request{Session: "s-1", By: "hub", Asked: now.Add(time.Minute)})
	if again.Nonce != r.Nonce || again.By != "operator" {
		t.Errorf("asked twice: %+v %+v", r, again)
	}
	if d, _ := Deliver(dirs, "acme", "builder", "s-2", false); d != Nothing {
		t.Error("another session was told")
	}
	if Delivered(dirs, "acme", "builder", r) {
		t.Error("delivered before the wake")
	}
	if d, _ := Deliver(dirs, "acme", "builder", "s-1", false); d != Tell {
		t.Error("its own session was not told")
	}
	if d, _ := Deliver(dirs, "acme", "builder", "s-1", false); d != Nothing {
		t.Error("told twice by the wake")
	}
	if d, _ := Deliver(dirs, "acme", "builder", "s-1", true); d != Tell {
		t.Error("the Stop block did not tell it")
	}
	if d, _ := Deliver(dirs, "acme", "builder", "s-1", true); d != Nothing {
		t.Error("blocked twice")
	}
	if !Delivered(dirs, "acme", "builder", r) {
		t.Error("not marked delivered")
	}
	if kept, _ := Ask(t.Context(), dirs, "acme", "builder", Request{Session: "s-1", By: "operator", Asked: now.Add(2 * time.Minute)}); kept.Nonce != r.Nonce {
		t.Error("a stop checking again on a told request asked anew")
	}
	// Refused over unsaved work, then asked again once the work can be
	// saved: a new request the hooks tell again. It fails against
	// the Ask that kept the refused request for good.
	if err := Refused(t.Context(), dirs, "acme", "builder", r); err != nil {
		t.Fatal(err)
	}
	re, _ := Ask(t.Context(), dirs, "acme", "builder", Request{Session: "s-1", By: "operator", Asked: now.Add(3 * time.Minute)})
	if re.Nonce == r.Nonce || Delivered(dirs, "acme", "builder", re) {
		t.Errorf("a stop asked again after a refusal kept the old request: %+v", re)
	}
	if d, _ := Deliver(dirs, "acme", "builder", "s-1", false); d != Tell {
		t.Error("the new request was not told")
	}
	r2, _ := Ask(t.Context(), dirs, "acme", "builder", Request{Session: "s-3", By: "operator", Asked: now})
	if r2.Nonce == r.Nonce || Delivered(dirs, "acme", "builder", r2) {
		t.Error("a new session's request kept the old one's marks")
	}
	p, _ := Path(dirs, "acme", "builder")
	_ = os.WriteFile(p, []byte("{"), 0o600)
	if d, _ := Deliver(dirs, "acme", "builder", "s-3", false); d != Nothing {
		t.Error("an unreadable request told")
	}
	if err := Clear(t.Context(), dirs, "acme", "builder"); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dirs, "acme", "builder"); !errors.Is(err, ErrNone) {
		t.Errorf("after clear: %v", err)
	}
	if err := Clear(t.Context(), dirs, "acme", "builder"); err != nil {
		t.Errorf("a second clear: %v", err)
	}
	if _, err := Path(dirs, "acme", "../x"); err == nil {
		t.Error("a name outside the state folder")
	}
}

// A refusal's time is the one its mark holds, from the same clock as
// the session's own idle time, not its file's modification time, which a
// coarser clock stamps up to a tick behind: a refusal made just after the
// session went idle then read as made before it, and the watch refused it
// again the next round. A mark written before the time was kept is read by
// its file's time, as before.
//
// What it costs when this fails: an agent held down by a refused stop is
// refused again every round while it stays settled with unsaved work.
func TestARefusalsTimeIsTheOneItsMarkHolds(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	r, err := Ask(t.Context(), dirs, "acme", "builder", Request{Session: "s1", By: "operator", Asked: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	if err := Refused(t.Context(), dirs, "acme", "builder", r); err != nil {
		t.Fatal(err)
	}
	p, _ := marker(dirs, "acme", "builder", refusedFile)
	old := before.Add(-time.Hour)
	if err := os.Chtimes(p, old, old); err != nil { // a file clock behind the refusal
		t.Fatal(err)
	}
	if at := RefusedAt(dirs, "acme", "builder", r); at.Before(before) {
		t.Errorf("refused at %v, read from the file's time; want at or after %v", at, before)
	}
	if !marked(dirs, "acme", "builder", refusedFile, r.Nonce) {
		t.Error("a mark with its time is not read as marked")
	}
	if err := mark(dirs, "acme", "builder", refusedFile, r.Nonce); err != nil { // as v0.1.6 wrote it
		t.Fatal(err)
	}
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if at := RefusedAt(dirs, "acme", "builder", r); !at.Equal(old) {
		t.Errorf("an old mark: %v, want its file's time %v", at, old)
	}
	if other := RefusedAt(dirs, "acme", "builder", Request{Nonce: "other"}); !other.IsZero() {
		t.Errorf("another request's refusal: %v", other)
	}
}

// A caller asks under a state folder it is given, with no process environment to set, so the
// test runs in parallel: the request lands under that folder, Read finds it there, another
// folder holds none, and asking again keeps the one request.
//
// What it costs when this fails: Ask reads the machine's own state folder, and a test that
// calls it writes into a real person's stand-down files, or needs t.Setenv, which panics under
// t.Parallel.
func TestAskAsksUnderTheFolderItIsGiven(t *testing.T) {
	t.Parallel()
	state, other := isolate.TempDir(t), isolate.TempDir(t)
	now := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	r, err := Ask(t.Context(), paths.Dirs{State: state}, "acme", "builder", Request{Session: "s-1", By: "operator", Asked: now})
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
	again, err := Ask(t.Context(), paths.Dirs{State: state}, "acme", "builder", Request{Session: "s-1", By: "hub", Asked: now.Add(time.Minute)})
	if err != nil || again.Nonce != r.Nonce || again.By != "operator" {
		t.Errorf("asked twice: %+v %v", again, err)
	}
}
