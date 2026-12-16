package lifecycle_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// roled is a fake launcher with every optional role a caller asks a
// launcher for, each noting that it was reached.
type roled struct {
	*fakelauncher.Launcher
	reached []string
}

func (r *roled) reach(role string) { r.reached = append(r.reached, role) }

func (r *roled) Provide(context.Context, ws.Workspace) (ws.Provided, error) {
	r.reach("workspace")
	return ws.Provided{Dir: "/agents/builder-2", Branch: "skein/builder-2"}, nil
}

func (r *roled) Layouts([]string) ([]spec.LayoutUse, error) {
	r.reach("layouts")
	return []spec.LayoutUse{{Launcher: r.Name()}}, nil
}

func (r *roled) Moves(context.Context, string, []string) ([]spec.Move, error) {
	r.reach("moves")
	return []spec.Move{{Launcher: r.Name()}}, nil
}

func (r *roled) Move(context.Context, string, spec.Move) error { r.reach("move"); return nil }

func (r *roled) Unseen(string) ([]spec.UnseenRecord, error) {
	r.reach("unseen")
	return []spec.UnseenRecord{{Launcher: r.Name()}}, nil
}

func (r *roled) Orphans(context.Context, string, func(string) bool) ([]spec.Orphan, error) {
	r.reach("orphans")
	return []spec.Orphan{{Launcher: r.Name()}}, nil
}

func (r *roled) ArchiveOrphan(context.Context, string, spec.Orphan) error {
	r.reach("archive orphan")
	return nil
}

func (r *roled) Retire(context.Context, string, spec.Handle, spec.Settled) error {
	r.reach("retire")
	return nil
}

func (r *roled) ListAll(context.Context) ([]spec.Labelled, error) {
	r.reach("list all")
	return []spec.Labelled{{Project: "acme"}}, nil
}

func (r *roled) CloseDead(context.Context, spec.Handle) error { r.reach("close dead"); return nil }

func (r *roled) Reach(context.Context, string) []string { r.reach("reach"); return nil }

func (r *roled) ActsAs(context.Context) (string, error) { r.reach("acts as"); return "hub", nil }

func (r *roled) Scope() string { return "acme" }

// bare is a launcher with spec.Launcher's methods and no role.
type bare struct{ spec.Launcher }

// roleCase is one role and how a caller reaches it: n is what the role
// answered with, and none whether err is the answer of a launcher without
// the role.
type roleCase struct {
	role string
	use  func(ctx context.Context, l spec.Launcher) (n int, err error)
	none func(err error) bool
}

// roleCases are the roles app/lifecycle's, app/observe's and cli/cmd's
// callers ask a launcher for, each through the caller that asks.
func roleCases() []roleCase {
	isNil := func(err error) bool { return err == nil }
	is := func(want error) func(error) bool { return func(err error) bool { return errors.Is(err, want) } }
	isErr := func(err error) bool { return err != nil }
	one := func(err error) (int, error) {
		if err != nil {
			return 0, err
		}
		return 1, nil
	}
	mux := func(l spec.Launcher) *lifecycle.Mux {
		return &lifecycle.Mux{Default: l.Name(), By: map[string]spec.Launcher{l.Name(): l}}
	}
	return []roleCase{
		{"workspace", func(ctx context.Context, l spec.Launcher) (int, error) {
			_, err := lifecycle.Provide(ctx, l, ws.Workspace{Project: "acme", Agent: "builder-2"})
			return one(err)
		}, is(spec.ErrNotSupported)},
		{"layouts", func(_ context.Context, l spec.Launcher) (int, error) {
			u, err := lifecycle.Layouts(l, []string{"builder-2"})
			return len(u), err
		}, isNil},
		{"moves", func(ctx context.Context, l spec.Launcher) (int, error) {
			m, err := observe.Moves(ctx, l, "acme", []string{"builder-2"})
			return len(m), err
		}, isNil},
		{"move", func(ctx context.Context, l spec.Launcher) (int, error) {
			return one(lifecycle.MoveOne(ctx, l, "acme", spec.Move{Agent: "builder-2"}))
		}, is(spec.ErrKept)},
		{"unseen", func(_ context.Context, l spec.Launcher) (int, error) {
			u, err := lifecycle.Unseen(l, "acme")
			return len(u), err
		}, isNil},
		{"orphans", func(ctx context.Context, l spec.Launcher) (int, error) {
			o, err := observe.Orphans(ctx, l, "acme", func(string) bool { return true })
			return len(o), err
		}, isNil},
		{"archive orphan", func(ctx context.Context, l spec.Launcher) (int, error) {
			return one(lifecycle.ArchiveOrphan(ctx, l, "acme", spec.Orphan{}))
		}, is(spec.ErrKept)},
		{"retire", func(ctx context.Context, l spec.Launcher) (int, error) {
			// A launcher that retires nothing is not asked, and that is no error.
			return 0, lifecycle.Retire(ctx, l, "acme", spec.Handle{}, spec.Settled{})
		}, isNil},
		{"list all", func(ctx context.Context, l spec.Launcher) (int, error) {
			ls, err := mux(l).ListAll(ctx)
			return len(ls), err
		}, isErr},
		{"close dead", func(ctx context.Context, l spec.Launcher) (int, error) {
			return one(mux(l).CloseDead(ctx, spec.Handle{Launcher: l.Name(), Agent: "builder-2"}))
		}, is(spec.ErrNotSupported)},
		{"reach", func(ctx context.Context, l spec.Launcher) (int, error) {
			rs := lifecycle.Reachers(l)
			for _, r := range rs {
				r.Reach(ctx, "acme")
			}
			return len(rs), nil
		}, isNil},
		{"acts as", func(ctx context.Context, l spec.Launcher) (int, error) {
			as := lifecycle.Actors(l)
			for _, a := range as {
				if _, err := a.ActsAs(ctx); err != nil {
					return 0, err
				}
			}
			return len(as), nil
		}, isNil},
	}
}

// A launcher wrapped by app/edges, as cmd/skein wraps every one it builds,
// keeps each optional role it has: every caller that asks a launcher for
// one asks through spec.RoleOf, which follows the wrapper's Unwrap. A
// wrapped launcher without the role answers as it did unwrapped. Through
// a wrapped Mux, the agent's launcher's role is reached as well.
//
// What it costs when this fails: once the binary records its launchers,
// Superset's moves, layouts and orphans, and tmux's dead panes are never
// asked for, and skein says
// the launcher cannot do what it can.
func TestAWrappedLauncherKeepsItsRoles(t *testing.T) {
	ctx := context.Background()
	rec := &edges.Recorder{Now: func() time.Time { return time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC) },
		Append: func(event.Event) error { return nil }}
	inner := fakelauncher.New()
	inner.Label, inner.Caps.Workspace = "roled", true
	with := &roled{Launcher: inner}
	plain := fakelauncher.New()
	plain.Label, plain.Caps.Workspace = "bare", true
	wrappedWith, err := edges.WrapLauncher(rec, with)
	if err != nil {
		t.Fatal(err)
	}
	wrappedWithout, err := edges.WrapLauncher(rec, bare{plain})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := wrappedWith.(spec.Mover); ok {
		t.Fatal("the wrapper carries a role itself, so this test would prove nothing of Unwrap")
	}
	for _, c := range roleCases() {
		t.Run(c.role, func(t *testing.T) {
			before := len(with.reached)
			n, err := c.use(ctx, wrappedWith)
			if err != nil || !slices.Contains(with.reached[before:], c.role) {
				t.Errorf("the wrapped launcher with the role: %v, and the role reached is %v", err, with.reached[before:])
			}
			if c.role != "retire" && n == 0 {
				t.Errorf("the wrapped launcher with the role answered nothing")
			}
			if n, err := c.use(ctx, wrappedWithout); n != 0 || !c.none(err) {
				t.Errorf("the wrapped launcher without the role answered %d, %v", n, err)
			}
		})
	}
	m, err := edges.WrapLauncher(rec, &lifecycle.Mux{Default: "roled", By: map[string]spec.Launcher{"roled": wrappedWith}})
	if err != nil {
		t.Fatal(err)
	}
	before := len(with.reached)
	if _, err := lifecycle.Provide(ctx, m, ws.Workspace{Project: "acme", Agent: "builder-2"}); err != nil ||
		!slices.Contains(with.reached[before:], "workspace") {
		t.Errorf("through a wrapped Mux, the agent's launcher's workspace: %v, reached %v", err, with.reached[before:])
	}
	if got := lifecycle.OnWhich(m, "builder-2"); got != wrappedWith {
		t.Errorf("OnWhich through a wrapped Mux is %v, want the agent's launcher", got)
	}
}

// A launcher with neither role the wrapper records (spec.AllLister,
// spec.DeadCloser) answers the same wrapped as raw, word for word, through
// each caller: a Mux's ListAll and CloseDead, and spec.RoleOf, which the
// machine cap (cli/cmd's countMachine) branches on. The wrapper carries
// both roles' methods to record them; RoleOf hands them out only where the
// launcher underneath has the role.
//
// What it costs when this fails: wrapping a launcher that cannot list
// every project's sessions makes the machine cap read it as one that can,
// or a Mux's refusal changes its words.
func TestAWrappedLauncherWithoutARoleAnswersAsTheRawOne(t *testing.T) {
	ctx := context.Background()
	rec := &edges.Recorder{Now: func() time.Time { return time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC) },
		Append: func(event.Event) error { return nil }}
	plain := fakelauncher.New()
	plain.Label = "plain"
	raw := spec.Launcher(bare{plain})
	wrapped, err := edges.WrapLauncher(rec, raw)
	if err != nil {
		t.Fatal(err)
	}
	h := spec.Handle{Launcher: "plain", Agent: "builder-2"}
	mux := func(l spec.Launcher) *lifecycle.Mux {
		return &lifecycle.Mux{Default: "plain", By: map[string]spec.Launcher{"plain": l}}
	}
	same := func(what string, a, b error) {
		t.Helper()
		if a == nil || b == nil || a.Error() != b.Error() || errors.Is(a, spec.ErrNotSupported) != errors.Is(b, spec.ErrNotSupported) {
			t.Errorf("%s: raw %v, wrapped %v", what, a, b)
		}
	}
	_, rawErr := mux(raw).ListAll(ctx)
	_, wrappedErr := mux(wrapped).ListAll(ctx)
	same("a Mux's ListAll", rawErr, wrappedErr)
	same("a Mux's CloseDead", mux(raw).CloseDead(ctx, h), mux(wrapped).CloseDead(ctx, h))
	_, rawOK := spec.RoleOf[spec.AllLister](raw)
	_, wrappedOK := spec.RoleOf[spec.AllLister](wrapped)
	_, rawDead := spec.RoleOf[spec.DeadCloser](raw)
	_, wrappedDead := spec.RoleOf[spec.DeadCloser](wrapped)
	if rawOK || wrappedOK || rawDead || wrappedDead {
		t.Errorf("RoleOf: AllLister raw %v wrapped %v, DeadCloser raw %v wrapped %v; want none", rawOK, wrappedOK, rawDead, wrappedDead)
	}
}
