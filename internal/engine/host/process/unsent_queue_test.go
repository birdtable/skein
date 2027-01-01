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

// takingLater is asked with its events taken in through the same queue.
type takingLater struct{ *asked }

func (a takingLater) PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	return a.c.PutEventLater(ctx, e, payload)
}

// While skein-database is away, an unsent event is tried again and again and
// takes no place in the queue between its tries: its file is what keeps it. A
// write nothing else keeps stays queued. Both are stored once the database
// answers, the event once.
//
// What it costs when this fails: a database away for minutes has the queue
// full of copies of one event, each with its content in memory, and the
// decisions and rows that nothing else keeps are refused.
func TestAnUnsentEventTriedAgainFillsNoQueue(t *testing.T) {
	t.Parallel()
	for name, away := range map[string]func(ctx context.Context) error{
		"it hangs":        func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
		"it can't be met": func(context.Context) error { return errors.New("nothing listens") },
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
						try, cancel := context.WithTimeout(ctx, 6*time.Second) // the client's two tries of 3 seconds
						defer cancel()
						if err := away(try); err != nil {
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
				fl.dbs["acme"] = takingLater{db}

				left, cancel := context.WithCancel(t.Context())
				cancel()
				if err := db.PutDecision(left, spec.Decision{ID: "d1"}); !errors.Is(err, context.Canceled) {
					t.Fatalf("a write whose caller left: %v", err)
				}
				// as the take-in does with the event's file, which goes once it is answered
				take := func(tries int) error {
					var err error
					for range tries {
						if _, err = fl.putUnsent(ctx, []spec.EventPut{{Event: spec.SpoolEvent{ID: "e1", Project: "acme"}}}, true); err == nil {
							return nil
						}
						<-time.After(unsentAgain)
					}
					return err
				}
				if err := take(30); err == nil {
					t.Error("the event is taken in while the database is away")
				}
				if q.Waiting() != 1 {
					t.Errorf("%d writes wait after 30 tries of one event, want the decision alone", q.Waiting())
				}

				close(back)
				if err := take(5); err != nil {
					t.Errorf("the event once the database answers: %v", err)
				}
				<-time.After(time.Minute)
				if want := []string{"PutDecision", "PutEventLater"}; !slices.Equal(stored, want) || q.Waiting() != 0 {
					t.Errorf("stored %q with %d waiting, want %q", stored, q.Waiting(), want)
				}
			})
		})
	}
}
