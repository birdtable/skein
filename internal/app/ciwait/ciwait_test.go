package ciwait_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/ciwait"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// start is when every wait here begins.
func start() time.Time { return time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC) }

// aRun is a made-up run: when it was made, when it ends and how, and whether
// the list leaves it out.
type aRun struct {
	made, ends time.Time
	how        string
	offList    bool
}

// aForge is a repo's runs over a clock that moves only as a wait sleeps. fail
// is asked before each list, at the time it is made.
type aForge struct {
	now   time.Time
	runs  map[string]aRun
	fail  func(at time.Time) error
	lists []string
	ones  []string
}

func (f *aForge) read(id string) spec.CIRun {
	r := f.runs[id]
	out := spec.CIRun{ID: id, Name: "test", Status: "in_progress", Created: r.made, URL: "https://ci.example.com/" + id}
	if !f.now.Before(r.ends) {
		out.Status, out.Conclusion, out.Ended = "completed", r.how, r.ends
	}
	return out
}

func (f *aForge) RunList(_ context.Context, _ string, from, to time.Time) ([]spec.CIRun, error) {
	at := f.now.Sub(start()).String()
	if !from.IsZero() {
		at += " " + from.Format("15:04") + ".." + to.Format("15:04")
	}
	f.lists = append(f.lists, at)
	if f.fail != nil {
		if err := f.fail(f.now); err != nil {
			return nil, err
		}
	}
	var out []spec.CIRun
	for id, r := range f.runs {
		if !r.offList {
			out = append(out, f.read(id))
		}
	}
	return out, nil
}

func (f *aForge) Run(_ context.Context, _, id string) (spec.CIRun, error) {
	f.ones = append(f.ones, id)
	if _, ok := f.runs[id]; !ok {
		return spec.CIRun{}, errors.New("HTTP 404")
	}
	return f.read(id), nil
}

// wait is a wait on f for ids, its exit code and what it said and noted.
func (f *aForge) wait(ctx context.Context, most time.Duration, ids ...string) (code int, said, noted string) {
	f.now = start()
	var out, notes []string
	code = ciwait.Wait(ctx, ciwait.Deps{Forge: f, Now: func() time.Time { return f.now },
		Sleep: func(ctx context.Context, d time.Duration) error { f.now = f.now.Add(d); return ctx.Err() },
		Say:   func(s string) { out = append(out, s) }, Note: func(s string) { notes = append(notes, s) },
	}, ciwait.Ask{Repo: "acme/shop", IDs: ids, For: most})
	return code, strings.Join(out, "\n"), strings.Join(notes, "\n")
}

func ago(d time.Duration) time.Time { return start().Add(-d) }
func in(d time.Duration) time.Time  { return start().Add(d) }

// A wait asks one list a turn for all its runs, every 3 minutes: the first
// the repo's newest, then the runs made between the oldest and the newest it
// still waits for. It says each run once, as it ends, and exits 0 when all
// are green, 1 when one is not, skipped and cancelled too, and 3 when time
// is up first, naming the runs left and the line that goes on.
//
// What it costs when this fails: an agent takes a red or skipped run for a
// green one, or a wait for two runs spends the calls every fleet shares.
func TestAWaitEndsAsItsRunsDo(t *testing.T) {
	t.Parallel()
	runs := map[string]aRun{
		"7": {made: ago(20 * time.Minute), ends: in(4 * time.Minute), how: "success"},
		"8": {made: ago(10 * time.Minute), ends: in(7 * time.Minute), how: "success"},
		"9": {made: ago(5 * time.Minute), ends: in(time.Minute), how: "failure"},
		"5": {made: ago(5 * time.Minute), ends: ago(time.Minute), how: "skipped"},
	}
	for name, c := range map[string]struct {
		ids   []string
		most  time.Duration
		code  int
		said  []string
		lists []string
	}{
		"all green": {[]string{"7", "8", "7"}, time.Hour, 0,
			[]string{"7 test: success at 05:04Z, https://ci.example.com/7", "8 test: success at 05:07Z, https://ci.example.com/8", "green: 2 of 2"},
			[]string{"0s", "3m0s 04:40..04:50", "6m0s 04:40..04:50", "9m0s 04:50..04:50"}},
		"one red": {[]string{"7", "9"}, time.Hour, 1,
			[]string{"9 test: failure at 05:01Z, https://ci.example.com/9", "7 test: success at 05:04Z, https://ci.example.com/7", "not green: 1 of 2, 9"},
			[]string{"0s", "3m0s 04:40..04:55", "6m0s 04:40..04:40"}},
		"one skipped": {[]string{"5"}, time.Hour, 1, []string{"5 test: skipped at 04:59Z, https://ci.example.com/5", "not green: 1 of 1, 5"}, []string{"0s"}},
		"time up": {[]string{"7", "8"}, 5 * time.Minute, 3,
			[]string{"7 test: success at 05:04Z, https://ci.example.com/7", "time up: 1 of 2 not ended, 8 (in_progress). To go on: skein ci wait acme/shop 8"},
			[]string{"0s", "3m0s 04:40..04:50", "5m0s 04:40..04:50"}},
		"time up with a red one": {[]string{"9", "8"}, 3 * time.Minute, 1,
			[]string{"9 test: failure at 05:01Z, https://ci.example.com/9", "time up: 1 of 2 not ended, 8 (in_progress). To go on: skein ci wait acme/shop 8", "not green: 1 of 2, 9"},
			[]string{"0s", "3m0s 04:50..04:55"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &aForge{runs: runs}
			code, said, noted := f.wait(t.Context(), c.most, c.ids...)
			if code != c.code || said != strings.Join(c.said, "\n") || noted != "" {
				t.Errorf("exit %d, want %d; noted %q; said\n%s\nwant\n%s", code, c.code, noted, said, strings.Join(c.said, "\n"))
			}
			if !slices.Equal(f.lists, c.lists) || len(f.ones) != 0 {
				t.Errorf("lists asked at %q, want %q; runs asked alone: %q", f.lists, c.lists, f.ones)
			}
		})
	}
}

// A run the list leaves out is asked for by its id. One that can't be read
// even once ends the wait at once, exit 4, naming it; once every run was
// read, a turn that fails is noted once and made again; and while the
// forge's limit is used up nothing is asked before its reset.
//
// What it costs when this fails: a mistyped id is waited for all 40 minutes,
// one lost answer reads as a red run, or a wait goes on asking a forge that
// refuses every fleet.
func TestAWaitOnAForgeThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	old := map[string]aRun{"7": {made: ago(72 * time.Hour), ends: in(4 * time.Minute), how: "success", offList: true}}
	f := &aForge{runs: old}
	if code, said, _ := f.wait(t.Context(), time.Hour, "7"); code != 0 || !slices.Equal(f.ones, []string{"7", "7", "7"}) {
		t.Errorf("a run off the list: exit %d, asked alone %q, said %q", code, f.ones, said)
	}
	f = &aForge{runs: old}
	if code, said, _ := f.wait(t.Context(), time.Hour, "7", "404"); code != 4 || !strings.Contains(said, "run 404 of acme/shop could not be read: HTTP 404") || len(f.lists) != 1 {
		t.Errorf("a run that is not there: exit %d after %d lists, said %q", code, len(f.lists), said)
	}
	lost := errors.New("connection reset")
	f = &aForge{runs: old, fail: func(at time.Time) error {
		if at.After(start()) && at.Before(in(8*time.Minute)) {
			return lost
		}
		return nil
	}}
	if code, _, noted := f.wait(t.Context(), time.Hour, "7"); code != 0 || strings.Count(noted, "connection reset") != 1 || len(f.lists) != 4 {
		t.Errorf("two turns lost: exit %d after %d lists, noted %q", code, len(f.lists), noted)
	}
	reset := in(25 * time.Minute)
	f = &aForge{runs: old, fail: func(at time.Time) error {
		if at.Before(reset) {
			return &forgelimit.UsedUp{Resource: forgelimit.Core, Until: reset}
		}
		return nil
	}}
	if code, _, noted := f.wait(t.Context(), time.Hour, "7"); code != 0 || !slices.Equal(f.lists, []string{"0s", "25m0s"}) || !strings.Contains(noted, "05:25:00Z") {
		t.Errorf("the limit used up: exit %d, lists %q, noted %q", code, f.lists, noted)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	f = &aForge{runs: old}
	if code, said, _ := f.wait(ctx, time.Hour, "7"); code != 3 || !strings.HasPrefix(said, "stopped: 1 of 1 not ended") {
		t.Errorf("an interrupt: exit %d, said %q", code, said)
	}
}

// What is typed wrong is said before anything is asked.
//
// What it costs when this fails: a url pasted for an id is asked of the
// forge, and its answer is all the agent has to go on.
func TestAnAskThatIsWrong(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		repo, id string
		most     time.Duration
		want     string
	}{
		{"acme/shop", "7", time.Minute, ""},
		{"shop", "7", time.Minute, "owner/name"},
		{"acme/shop", "https://ci.example.com/7", time.Minute, "not a CI run's id"},
		{"acme/shop", "-7", time.Minute, "not a CI run's id"},
		{"acme/shop", "7", 0, "no time to wait"},
	} {
		got := ciwait.Ask{Repo: c.repo, IDs: []string{c.id}, For: c.most}.Wrong()
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s %s %s: %q, want %q", c.repo, c.id, c.most, got, c.want)
		}
	}
	if (ciwait.Ask{Repo: "acme/shop", For: time.Minute}).Wrong() == "" {
		t.Error("a wait for no run is not wrong")
	}
}
