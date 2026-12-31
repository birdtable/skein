package process

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// asked is acme's database as the Engine has it: its decisions go through a
// client's queue to a skein-database that send stands in for.
type asked struct {
	decided
	c *databaseclient.Client
}

func (a *asked) PutDecision(ctx context.Context, d spec.Decision) error {
	return a.c.PutDecision(ctx, d)
}

func (a *asked) DenyDecision(ctx context.Context, d spec.Decision) error {
	return a.c.DenyDecision(ctx, d)
}

// A call a guard let through is refused inTime before its hook gives up where
// skein-database hangs, and at once where it is given up on, and its deny is
// sent right behind its allow once the database answers. A call no guard
// decides is answered meanwhile, waiting for nothing.
//
// What it costs when this fails: a push waits on a database that hangs until
// its hook gives up with no word of why, one goes through with nothing stored
// of it, the record says allow of a call that was refused, or every tool call
// of a fleet stops with its database.
func TestAGuardedCallIsRefusedWhereItsDecisionIsNotConfirmed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		away func(ctx context.Context) error // what a message meets while the database is away
		most time.Duration                   // until the refusal
		late bool
	}{
		"it hangs":         {away: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, most: 5 * time.Second, late: true},
		"it can't be met":  {away: func(context.Context) error { return errors.New("nothing listens") }, most: 3 * time.Second},
		"the call is slow": {away: func(context.Context) error { <-time.After(5500 * time.Millisecond); return nil }, most: 5 * time.Second, late: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				back := make(chan struct{})
				var stored []string
				q := databaseclient.NewQueue(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
					select {
					case <-back:
					default:
						// The client gives a write two tries of 3 seconds.
						try, cancel := context.WithTimeout(ctx, 6*time.Second)
						defer cancel()
						if err := c.away(try); err != nil {
							return spec.DatabaseAnswer{}, err
						}
					}
					stored = append(stored, m.Name)
					return spec.DatabaseAnswer{}, nil
				}, 10)
				ctx, end := context.WithCancel(t.Context())
				defer end()
				go q.Run(ctx)
				fl := plainFleet(t, &bound{decided: acmeDB(), easy: true}, func(context.Context, spec.BindingRows) {})
				db := &asked{decided: acmeDB(), c: databaseclient.New(q.Send, "run")}
				fl.dbs["acme"] = db

				start := time.Now()
				ask := spec.HookAsk{ID: "q1", Event: "PreToolUse", Guard: "gate", Caller: spec.HookCaller{Project: "acme"}, By: start.Add(10 * time.Second)}
				a, err := fl.Decide(t.Context(), ask)
				if err == nil || a.Decision != "" || errors.Is(err, errTooLate) != c.late {
					t.Errorf("the guarded call: %+v, %v, want no answer, too late %t", a, err, c.late)
				}
				if took := time.Since(start); took > c.most || c.late && took != c.most {
					t.Errorf("refused after %s, want %s", took, c.most)
				}

				start = time.Now()
				ask.ID, ask.Guard, ask.By = "q2", "", start.Add(5*time.Second)
				if a, err := fl.Decide(t.Context(), ask); err != nil || a.Decision != spec.HookAllow || time.Since(start) != 0 {
					t.Errorf("a call no guard decides: %+v, %v after %s, want an answer at once", a, err, time.Since(start))
				}

				close(back)
				_, _ = q.Send(t.Context(), spec.DatabaseMessage{Name: "PutEvent"})
				<-time.After(3 * time.Minute)
				if want := []string{"PutDecision", "DenyDecision", "PutEvent"}; !slices.Equal(stored, want) || q.Waiting() != 0 {
					t.Errorf("stored %q with %d waiting, want %q", stored, q.Waiting(), want)
				}
			})
		})
	}
}
