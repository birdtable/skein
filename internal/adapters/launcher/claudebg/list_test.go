package claudebg

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// List holds a project's sessions by skein's record of each, and only while
// claude lists a process for one: another project's is not held, a session
// named like the project's but started by hand is not held, and a closed
// one is gone from it. ListAll holds every project's once, each under its
// project, and the hand-started one under none.
//
// What it costs when this fails: a round counts another project's agent or
// a person's session as its own and closes it at a stop, or does not count
// its own and starts the agent twice (R2).
func TestListHoldsOnlyWhatSkeinsRecordsNameAndClaudeStillRuns(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	mine := h.begun(t)
	theirs, err := h.Start(ctx, "acme-web", "hub", builder(isolate.TempDir(t)))
	if err != nil {
		t.Fatal(err)
	}
	h.plant(t, "", "byhand", "acme_builder-3")
	for project, want := range map[string][]string{"acme": {mine.Key}, "acme-web": {theirs.Key}} {
		if hs, err := h.List(ctx, project); err != nil || !slices.Equal(keys(hs), want) {
			t.Errorf("List(%s): %v, %v; want %v", project, keys(hs), err, want)
		}
	}
	asked := len(h.calls(t))
	if hs, err := h.List(ctx, "tidy"); err != nil || hs != nil || len(h.calls(t)) != asked {
		t.Errorf("List of a project with no record: %+v, %v, after %d more calls; want none, and claude not asked", hs, err, len(h.calls(t))-asked)
	}
	all, err := h.ListAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range all {
		got[l.Handle.Key] += l.Project + "/" + l.Handle.Agent + ";"
	}
	want := map[string]string{mine.Key: "acme/builder-2;", theirs.Key: "acme-web/hub;", "byhand": "/;"}
	for key, w := range want {
		if got[key] != w {
			t.Errorf("ListAll holds %s as %q, want %q (all: %+v)", key, got[key], w, all)
		}
	}
	if len(got) != len(want) {
		t.Errorf("ListAll holds %v, want only %v", got, want)
	}
	if err := h.Close(ctx, mine, 0); err != nil {
		t.Fatal(err)
	}
	if hs, err := h.List(ctx, "acme"); err != nil || len(hs) != 0 {
		t.Errorf("List(acme) after its session closed: %+v, %v", hs, err)
	}
}

// A list that cannot be read is unread, with the error, and never read as
// gone or as empty: State says unread, List and ListAll fail, Outside is
// unread with no list, and neither a settled close nor a dead close touches
// the session.
//
// What it costs when this fails: one bad answer from claude reads as every
// agent gone, and the round starts the whole roster again beside the
// sessions still running (R5).
func TestAListThatCannotBeReadIsUnreadNeverGone(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	mine := h.begun(t)
	if got := h.held(t, mine); got != spec.HoldHeld {
		t.Fatalf("with a list that reads, the session is %v, want held", got)
	}
	for _, mode := range []string{"garbage", "fail"} {
		h.mode(t, mode)
		if hold, _, err := h.State(ctx, mine); err == nil || hold.Is != spec.HoldUnread {
			t.Errorf("%s: State %+v, %v; want unread with the error", mode, hold, err)
		}
		if hs, err := h.List(ctx, "acme"); err == nil || hs != nil {
			t.Errorf("%s: List %+v, %v; want the error and no list", mode, hs, err)
		}
		if all, err := h.ListAll(ctx); err == nil || all != nil {
			t.Errorf("%s: ListAll %+v, %v; want the error and no list", mode, all, err)
		}
		if outs, err := h.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
			t.Errorf("%s: Outside %+v, %v; want unread and no list", mode, outs, err)
		}
		if err := h.CloseSettled(ctx, mine, 0, settled()); !errors.Is(err, spec.ErrOutsideUnread) {
			t.Errorf("%s: a settled close: %v, want it refused while the list is unread", mode, err)
		}
		if err := h.CloseDead(ctx, mine); !errors.Is(err, spec.ErrNotDead) {
			t.Errorf("%s: a dead close: %v, want ErrNotDead", mode, err)
		}
	}
	h.mode(t, "")
	if got := h.held(t, mine); got != spec.HoldHeld {
		t.Errorf("after the unread lists the session is %v, want it still held", got)
	}
}

// Outside is every live background session no record of skein's names:
// the one started by hand, and one skein closed that a person then resumed
// by hand, but not skein's own. A launcher that cannot ask claude, has no
// state folder, or holds a record it cannot read says unread, never none.
//
// What it costs when this fails: status says nobody else's session runs on
// the machine from a launcher that could not tell, or skein closes a
// session a person took back.
func TestOutsideIsEveryLiveSessionNoRecordNames(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	mine := h.begun(t)
	h.plant(t, "", "byhand", "scratch")
	want := []spec.Outside{{Launcher: Name, Key: "byhand", Name: "scratch"}}
	if outs, err := h.Outside(ctx, "acme"); err != nil || !slices.Equal(outs, want) {
		t.Errorf("Outside: %+v, %v; want %+v", outs, err, want)
	}
	resumed := h.listed(t, mine.Key).SessionID
	if err := h.Close(ctx, mine, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Exec(ctx, []string{Name, "--bg", "--resume", resumed}); err != nil {
		t.Fatal(err)
	}
	want = append(want, spec.Outside{Launcher: Name, Key: mine.Key, Name: "acme_builder-2"})
	outs, err := h.Outside(ctx, "acme")
	slices.SortFunc(want, func(a, b spec.Outside) int { return strings.Compare(a.Key, b.Key) })
	if err != nil || !slices.Equal(outs, want) {
		t.Errorf("Outside once a person resumed the session skein closed: %+v, %v; want %+v", outs, err, want)
	}
	if hs, err := h.List(ctx, "acme"); err != nil || len(hs) != 0 {
		t.Errorf("List holds the session a person resumed: %+v, %v", hs, err)
	}

	for name, l := range map[string]*Launcher{
		"no way to ask claude": {Records: h.Records},
		"no state folder":      {Run: Exec},
	} {
		if outs, err := l.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
			t.Errorf("%s: Outside %+v, %v; want unread and no list", name, outs, err)
		}
	}
	if err := os.WriteFile(filepath.Join(h.Records, "acme", recordsFolder, "hub.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if outs, err := h.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
		t.Errorf("with a record that does not read: Outside %+v, %v; want unread and no list", outs, err)
	}
	if err := os.Remove(filepath.Join(h.Records, "acme", recordsFolder, "hub.json")); err != nil {
		t.Fatal(err)
	}
}
