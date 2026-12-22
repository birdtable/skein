package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// R2: Outside lists the tmux sessions that carry no skein label, against the
// fake, and none of the labelled ones, of this project or another; listing
// closes nothing; a tmux that cannot be asked, or prints a line that is no
// session, is unread, never an empty list.
//
// What it costs when this fails: skein counts a person's own session as its
// agent and closes it, or reports no outside sessions when it could not look.
func TestOutside(t *testing.T) {
	dir := fakeTmux(t)
	ctx := context.Background()
	tm := &Launcher{Run: Exec}

	if outs, err := tm.Outside(ctx, "acme"); err != nil || len(outs) != 0 {
		t.Fatalf("no server: %v %v", outs, err)
	}
	if _, err := tm.Start(ctx, "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Start(ctx, "other", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	// a person's own session, its name looking like the project's
	if _, err := Exec(ctx, []string{"tmux", "new-session", "-d", "-s", "acme_mine", "--", "sh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Exec(ctx, []string{"tmux", "new-session", "-d", "-s", "scratch", "--", "sh"}); err != nil {
		t.Fatal(err)
	}

	outs, err := tm.Outside(ctx, "acme")
	if err != nil || len(outs) != 2 {
		t.Fatalf("%+v %v", outs, err)
	}
	for i, k := range []string{"acme_mine", "scratch"} {
		if want := (spec.Outside{Launcher: "tmux", Key: k, Name: k}); outs[i] != want {
			t.Errorf("%d: %+v, want %+v", i, outs[i], want)
		}
	}
	for _, s := range []string{"acme_builder-2", "other_builder-2", "acme_mine", "scratch"} {
		if _, err := os.Stat(filepath.Join(dir, "sessions", s)); err != nil {
			t.Errorf("listing closed %s: %v", s, err)
		}
	}

	// a tmux that cannot be asked, or prints what is not a session
	broken := &Launcher{Run: func(context.Context, []string) ([]byte, error) { return nil, errors.New("exec: tmux: not found") }}
	if outs, err := broken.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
		t.Errorf("unreadable: %v %v", outs, err)
	}
	for _, line := range []string{"\tacme\thub\n", "acme_hub\tacme\thub\tmore\n", "scratch\n\t\t\n"} {
		odd := &Launcher{Run: func(context.Context, []string) ([]byte, error) { return []byte(line), nil }}
		if outs, err := odd.Outside(ctx, "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
			t.Errorf("%q, a line that is not a session: %v %v", line, outs, err)
		}
	}
}
