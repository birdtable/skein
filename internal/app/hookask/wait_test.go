package hookask

import (
	"cmp"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// idle is one session's wait at a stop as the small program runs it: what
// its files read as, who its wait is, the read the Engine holds, and each
// look skein was started for, with what it was handed.
type idle struct {
	mu    sync.Mutex // guards stamp and who, which a test changes while the wait reads them
	stamp string
	who   string
	first bool
	ended bool
	down  bool
	wake  chan int
	reads []int
	looks int
	stdin string
	says  int // what skein's look exits with
}

// wait runs Serve's wait at a stop in a bubble and is its exit once it ends.
func (i *idle) wait(t *testing.T, env map[string]string, payload string) <-chan int {
	t.Helper()
	i.wake = make(chan int)
	p := Ports{
		Getenv: func(k string) string { return env[k] }, In: strings.NewReader(payload), Out: io.Discard, Err: io.Discard,
		State:   func() (string, error) { return filepath.Abs("/state/skein") },
		HandOff: func(io.Reader, *Handed) int { t.Error("the wait was handed on"); return 0 },
		Look: func(in io.Reader) int {
			b, err := io.ReadAll(in)
			if err != nil {
				t.Error(err)
			}
			i.looks, i.stdin = i.looks+1, string(b)
			return i.says
		},
		Wait: func(string, Env) Waiting {
			return Waiting{
				Clock:  WaitClock{Ended: func() bool { return i.ended }, Hold: i.hold},
				Claim:  func(who string) error { i.claim(who); return nil },
				Held:   func(who string) bool { i.mu.Lock(); defer i.mu.Unlock(); return i.who == who },
				Stamps: func() string { i.mu.Lock(); defer i.mu.Unlock(); return i.stamp },
				First:  i.first,
			}
		},
		Now: time.Now,
	}
	code := make(chan int, 1)
	go func() { code <- Serve(t.Context(), []string{"hook", Runtime, EvStop, WaitAtStop}, p) }()
	return code
}

// claim makes who the agent's one wait.
func (i *idle) claim(who string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.who = who
}

// change has the watched files read as stamp.
func (i *idle) change(stamp string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.stamp = stamp
}

// hold is the Engine's held read.
func (i *idle) hold(ctx context.Context, after int, wait time.Duration) (int, error) {
	i.reads = append(i.reads, after)
	if i.down {
		return after, errors.New("skein-engine is down")
	}
	select {
	case mark := <-i.wake:
		return mark, nil
	case <-ctx.Done():
		return after, ctx.Err()
	case <-time.After(wait):
		return after, nil
	}
}

// pass lets d of the bubble's clock go by.
func pass(d time.Duration) {
	time.Sleep(d) //nolint:forbidigo // the synctest bubble's clock: no real time passes
	synctest.Wait()
}

// An idle session's wait is the small program on one held read: an hour with
// nothing to tell starts skein not once, and a note starts it once, for a
// look, whose wake is the wait's own.
//
// What it costs when this fails: each idle agent keeps the whole of skein in
// memory or starts it over and over, or its note waits.
func TestAnIdleSessionWaitsWithoutSkein(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		i := &idle{stamp: "a", says: 2}
		code := i.wait(t, skeins, `{"session_id":"s1"}`)
		pass(time.Hour)
		if i.looks != 0 || len(i.reads) != 1 {
			t.Fatalf("an idle hour started skein %d times and made %d reads, want none and the one held", i.looks, len(i.reads))
		}
		i.wake <- 1
		pass(time.Second)
		select {
		case got := <-code:
			if got != 2 || i.looks != 1 {
				t.Errorf("a note: exit %d after %d looks, want 2 after one", got, i.looks)
			}
		default:
			t.Fatal("1s after its note the session still waits")
		}
		if i.stdin != `{"session_id":"s1"}` {
			t.Errorf("skein looked with stdin %q, want the stop's payload", i.stdin)
		}
	})
}

// A look that wakes no one, a note the operator's focus holds back, is waited
// past; a file that changes with no word from the Engine starts a look all
// the same, within a check, or within a poll where the Engine is down; and
// a stand-down left waiting is looked for first.
//
// What it costs when this fails: a note held back starts skein without end,
// or an Engine that is down or silent leaves an idle agent deaf.
func TestTheSmallProgramLooksWhenSomethingMayHaveCome(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		i      *idle
		event  func(*idle)
		within time.Duration
		looks  int
	}{
		"a note no one is handed":              {event: func(i *idle) { i.wake <- 9 }, within: time.Hour, looks: 1},
		"a file changed, the Engine silent":    {event: func(i *idle) { i.change("b") }, within: 31 * time.Second, looks: 1},
		"a file changed, the Engine down":      {i: &idle{down: true}, event: func(i *idle) { i.change("b") }, within: 3 * time.Second, looks: 1},
		"nothing, the Engine down":             {i: &idle{down: true}, event: func(*idle) {}, within: time.Hour},
		"a stand-down that waited as it began": {i: &idle{first: true}, event: func(*idle) {}, within: time.Hour, looks: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				i := cmp.Or(c.i, &idle{})
				code := i.wait(t, skeins, `{}`)
				pass(5 * time.Minute)
				c.event(i)
				pass(c.within)
				if i.looks != c.looks {
					t.Errorf("skein was started %d times, want %d", i.looks, c.looks)
				}
				i.claim("a newer stop")
				if got := <-code; got != 0 {
					t.Errorf("a replaced wait ended %d, want 0", got)
				}
			})
		})
	}
}

// A wait no one is to have is not begun: a print session, which does not end
// while one runs, a contract of another skein and a payload that does not
// read are 0 at once; and a session that ended ends its wait.
//
// What it costs when this fails: a claude -p run hangs for a day, or a closed
// session's wait stays and takes the agent's next note.
func TestAWaitThatIsNotToBe(t *testing.T) {
	t.Parallel()
	with := func(k, v string) map[string]string {
		return map[string]string{"SKEIN_FLEET": "acme", "SKEIN_AGENT": "builder-2", k: v}
	}
	for name, c := range map[string]struct {
		env     map[string]string
		payload string
		ended   bool
		begun   bool
	}{
		"print mode":       {env: with("CLAUDE_CODE_ENTRYPOINT", "sdk-cli"), payload: "{}"},
		"another contract": {env: with(EnvContract, "1"), payload: "{}"},
		"no payload":       {env: skeins},
		"a torn payload":   {env: skeins, payload: `{"session`},
		"a session ended":  {env: skeins, payload: "{}", ended: true, begun: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				i := &idle{ended: c.ended}
				code := i.wait(t, c.env, c.payload)
				pass(time.Minute)
				select {
				case got := <-code:
					if got != 0 || i.looks != 0 || (i.who != "") != c.begun {
						t.Errorf("exit %d, %d looks, begun %v; want 0, none, %v", got, i.looks, i.who != "", c.begun)
					}
				default:
					t.Fatal("it still waits a minute on")
				}
			})
		})
	}
}
