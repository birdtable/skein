package lifecycle_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/claudebg"
	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func twoLaunchers() (*lifecycle.Mux, *fakelauncher.Launcher, *fakelauncher.Launcher) {
	tm, ss := fakelauncher.New(), fakelauncher.New()
	tm.Label, ss.Label = "tmux", "superset"
	return &lifecycle.Mux{Default: "tmux", By: map[string]spec.Launcher{"tmux": tm, "superset": ss}}, tm, ss
}

// A session skein did not start is listed and left alone. A project on
// two launchers lists both launchers' outside sessions, each under its own
// launcher's key and name, and a close of one, through the Mux, is refused
// before anything is closed.
//
// What it costs when this fails: status lists only the project launcher's
// strangers and misses the other's, or a stop closes a session a person
// opened by hand.
func TestTheMuxListsEveryLaunchersOutsideAndLeavesThemAlone(t *testing.T) {
	ctx := context.Background()
	m, tm, ss := twoLaunchers()
	h := tm.AddOutside("acme", "scratch", "scratch")
	ss.AddOutside("acme", "ws-71", "notes")
	ss.AddOutside("other", "ws-9", "elsewhere")
	got, err := m.Outside(ctx, "acme")
	want := []spec.Outside{{Launcher: "tmux", Key: "scratch", Name: "scratch"}, {Launcher: "superset", Key: "ws-71", Name: "notes"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Outside = %v, %v, want %v", got, err, want)
	}
	if err := m.Close(ctx, h, 0); !errors.Is(err, spec.ErrOutside) || !strings.Contains(err.Error(), "scratch") {
		t.Errorf("a close of an outside session: %v", err)
	}
	if outs, _ := m.Outside(ctx, "acme"); len(outs) != 2 {
		t.Errorf("after the refused close: %v", outs)
	}
}

// A launcher that cannot say what else it holds is unread, never an
// empty list. Through the Mux the others are still listed and the error
// names the unread one; with every launcher unread there is no list at all.
//
// What it costs when this fails: a machine whose tmux could not be read says
// it holds nothing skein did not start, and a person's sessions go unseen.
func TestAnUnreadOutsideIsNeverAnEmptyList(t *testing.T) {
	ctx := context.Background()
	m, tm, ss := twoLaunchers()
	ss.AddOutside("acme", "ws-71", "notes")
	tm.OutsideUnread = true
	got, err := m.Outside(ctx, "acme")
	if !errors.Is(err, spec.ErrOutsideUnread) || !strings.Contains(err.Error(), "tmux") || len(got) != 1 {
		t.Errorf("one launcher unread: %v, %v", got, err)
	}
	ss.OutsideUnread = true
	if got, err := m.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || got != nil {
		t.Errorf("every launcher unread: %v, %v", got, err)
	}
	// Each leaves this list as it reads its own: superset did.
	for _, l := range []spec.Launcher{&tmux.Launcher{}, &claudebg.Launcher{}} {
		if got, err := l.Outside(ctx, "acme"); got != nil || !errors.Is(err, spec.ErrOutsideUnread) || !strings.Contains(err.Error(), l.Name()) {
			t.Errorf("%s until it reads its own: %v, %v", l.Name(), got, err)
		}
	}
}
