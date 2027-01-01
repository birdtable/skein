//go:build cgo

package main

// A probe, on a branch of its own and never merged: where the Engine is, and who
// answers beside it, while /engine-run gets no answer, and what rounds a quiet
// fleet made.

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// patience is how long an answer is waited for before the dump: under the
// client's own 3 s, whose end cancels the request and may free what it waits on.
const patience = 2900 * time.Millisecond

// A watched is an Engine whose every answer to /engine-run is timed.
type watched struct {
	t      *testing.T
	state  string
	began  time.Time
	stacks func(n int) string // the Engine's goroutines, nil where it is a program of its own

	mu     sync.Mutex
	took   []string // each answer's time
	slow   int      // answers of a second or more
	most   time.Duration
	late   []string // where this process itself was not run for half a second
	rounds map[time.Time]string
}

func at(began time.Time) string { return fmt.Sprintf("%.1fs", time.Since(began).Seconds()) }

func loadNow() string {
	l, err := load.Read()
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("load %.1f %.1f on %d CPUs", l.One, l.Five, l.CPUs)
}

func watchOn(t *testing.T, state string, stacks func(int) string) *watched {
	t.Helper()
	w := &watched{t: t, state: state, began: time.Now(), stacks: stacks, rounds: map[time.Time]string{}}
	stop := make(chan struct{})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for last := time.Now(); ; last = time.Now() {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
			if d := time.Since(last); d > 550*time.Millisecond {
				w.mu.Lock()
				w.late = append(w.late, fmt.Sprintf("%s at %s", d.Round(time.Millisecond), at(w.began)))
				w.mu.Unlock()
			}
		}
	}()
	first := loadNow()
	t.Cleanup(func() {
		close(stop)
		<-ended
		t.Logf("PROBE answers %d, of a second or more %d, longest %s: %s", len(w.took), w.slow, w.most.Round(time.Millisecond), strings.Join(w.took, " "))
		t.Logf("PROBE at the start %s, at the end %s; the test itself not run for half a second: %v", first, loadNow(), w.late)
	})
	return w
}

// ownRun is client's OwnRun, timed; with no answer within patience it says who
// answers beside it (silence).
func (w *watched) ownRun(ctx context.Context, client engineclient.Client) (spec.EngineOwnRun, error) {
	type answer struct {
		own spec.EngineOwnRun
		err error
	}
	from := time.Now()
	got := make(chan answer, 1)
	go func() {
		own, err := client.OwnRun(ctx)
		got <- answer{own, err}
	}()
	select {
	case a := <-got:
		d := time.Since(from)
		w.took = append(w.took, d.Round(time.Millisecond).String())
		w.most = max(w.most, d)
		if d >= time.Second {
			w.slow++
			w.t.Logf("PROBE a slow answer: %s, asked %s after the start, %s", d.Round(time.Millisecond), at(w.began), loadNow())
		}
		return a.own, a.err
	case <-time.After(patience):
	}
	w.silence(ctx, client, from)
	a := <-got
	return a.own, fmt.Errorf("PROBE UNANSWERED: /engine-run gave no answer within %s: %w", patience, a.err)
}

// silence says, while an ask of /engine-run is still out, who answers beside it:
// the Engine's door from memory, its ledger, and skein-database itself, each
// asked on its own. An Engine that is a child of the test prints its own
// stacks, and again two seconds later; none of it ends anything.
func (w *watched) silence(ctx context.Context, client engineclient.Client, since time.Time) {
	w.t.Logf("PROBE UNANSWERED at %s, %s", at(w.began), loadNow())
	db := databaseclient.At(w.state)
	defer db.Close()
	asks := map[string]func(context.Context) error{
		"the door, are you up":          client.Up,
		"the door, which fleets":        func(ctx context.Context) error { _, err := client.Fleets(ctx); return err },
		"the Engine, acme's ledger":     func(ctx context.Context) error { return client.LedgerAfter(ctx, "acme", "", 0, io.Discard) },
		"the Engine, its own run again": func(ctx context.Context) error { _, err := client.OwnRun(ctx); return err },
		"skein-database, its health":    func(ctx context.Context) error { _, err := db.Health(ctx); return err },
		"skein-database, the Engine's runs": func(ctx context.Context) error {
			_, err := databaseclient.New(db.To("machine"), "").RunsOfEngine(ctx, "box")
			return err
		},
	}
	steps := map[string]func(context.Context) error{
		"step, the databases' footprints": func(ctx context.Context) error { _, err := db.Footprints(ctx); return err },
		"step, the process table":         func(context.Context) error { _, err := proc.ReadTable(); return err },
		"step, this process's footprint":  func(context.Context) error { _, err := proc.Footprint(os.Getpid()); return err },
		"step, the Engine's processes()": func(context.Context) error {
			(&processReader{read: proc.ReadTable, wait: tableWait}).processes()
			return nil
		},
	}
	var all sync.WaitGroup
	for who, ask := range steps { // each on its own, five times, so one that hangs is named
		all.Go(func() {
			for range 5 {
				from := time.Now()
				err := ask(ctx)
				w.t.Logf("PROBE %s, asked at %s: %s, %v", who, from.UTC().Format("15:04:05.000"), time.Since(from).Round(time.Millisecond), err)
				time.Sleep(300 * time.Millisecond)
			}
		})
	}
	if w.stacks != nil {
		all.Go(func() {
			for n := range 2 {
				w.t.Logf("PROBE DUMP %d of skein-engine, asked at %s\n%s\nPROBE END of dump %d", n+1, at(w.began), w.stacks(n), n+1)
				time.Sleep(2 * time.Second)
			}
		})
	}
	for who, ask := range asks {
		all.Go(func() {
			from := time.Now()
			err := ask(ctx)
			w.t.Logf("PROBE beside it, %s: %s, %v", who, time.Since(from).Round(time.Millisecond), err)
		})
	}
	all.Wait()
	for range 10 { // how long the silence lasts
		from := time.Now()
		own, err := client.OwnRun(ctx)
		w.t.Logf("PROBE after it, asked at %.1fs: %s, %v", from.Sub(w.began).Seconds(), time.Since(from).Round(time.Millisecond), err)
		if err == nil {
			for _, r := range own.Routes {
				if r.MaxMS >= 500 {
					w.t.Logf("PROBE a route's longest: %s by %s, %d calls, mean %.0f ms, longest %.0f ms", r.Route, r.Asker, r.Calls, r.MeanMS, r.MaxMS)
				}
			}
			w.roundsIn(ctx, client, since, time.Now())
			return
		}
	}
}

// stacksOn has the process it runs in write its stacks beside file each time
// that is asked for: file with .ask-<n> there is the ask.
func stacksOn(ctx context.Context, file string) {
	for n := 0; ctx.Err() == nil; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(fmt.Sprintf("%s.ask-%d", file, n)); err != nil {
			continue
		}
		var b bytes.Buffer
		worker.Stacks(&b, "the test asked", "it runs on")
		part := fmt.Sprintf("%s.part-%d", file, n)
		if os.WriteFile(part, b.Bytes(), 0o600) == nil {
			_ = os.Rename(part, fmt.Sprintf("%s.stacks-%d", file, n))
		}
		n++
	}
}

// stacksFrom asks the process that runs stacksOn over file for its stacks.
func stacksFrom(file string) func(int) string {
	return func(n int) string {
		if err := os.WriteFile(fmt.Sprintf("%s.ask-%d", file, n), nil, 0o600); err != nil {
			return err.Error()
		}
		for range 100 {
			if b, err := os.ReadFile(fmt.Sprintf("%s.stacks-%d", file, n)); err == nil {
				return string(b)
			}
			time.Sleep(100 * time.Millisecond)
		}
		return "none within 10 s: the process did not run its own goroutine either"
	}
}

// roundsIn prints each round of the Engine that ran in the silence from since to
// until, and the ones about it. It waits for the next round first: one the
// silence held up is listed once it has ended.
func (w *watched) roundsIn(ctx context.Context, client engineclient.Client, since, until time.Time) {
	time.Sleep(12 * time.Second)
	own, err := client.OwnRun(ctx)
	if err != nil {
		w.t.Logf("PROBE SILENCE %s, its rounds unread: %v", until.Sub(since).Round(time.Millisecond), err)
		return
	}
	in := 0
	var b strings.Builder
	for _, p := range own.Processes {
		for _, r := range p.Rounds {
			began := r.At.Add(-time.Duration(r.WallMS * float64(time.Millisecond)))
			where := "before"
			switch {
			case began.After(until):
				where = "after"
			case r.At.After(since):
				where = "IN THE SILENCE"
				in++
			}
			fmt.Fprintf(&b, "\n  round %s: began %.1fs, ended %.1fs, %.0f ms, %q, failed %q, steps %v",
				where, began.Sub(w.began).Seconds(), r.At.Sub(w.began).Seconds(), r.WallMS, r.Why, r.Failed, r.Steps)
		}
	}
	w.t.Logf("PROBE SILENCE from %.1fs to %.1fs, %s: %d rounds in it%s", since.Sub(w.began).Seconds(), until.Sub(w.began).Seconds(),
		until.Sub(since).Round(time.Millisecond), in, b.String())
}

// saw keeps every round own tells of, and whether it was left out for a
// question asked beside it.
func (w *watched) saw(own spec.EngineOwnRun, quiet string, asked []time.Time) {
	for _, p := range own.Processes {
		for _, r := range p.Rounds {
			how := "counted"
			switch {
			case r.Why != quiet:
				how = "not a quiet one"
			case ranBeside(r, asked):
				how = "LEFT OUT, a question ran beside it"
			}
			w.rounds[r.At] = fmt.Sprintf("ended %.1fs after the start, %.0f ms, why %q, %s, asks of a database %v, failed %q, steps %v",
				r.At.Sub(w.began).Seconds(), r.WallMS, r.Why, how, r.Database, r.Failed, r.Steps)
		}
	}
}

// tell prints every round seen, in order, under how the test ended.
func (w *watched) tell(how string) {
	var ends []time.Time
	out := 0
	for e, r := range w.rounds {
		ends = append(ends, e)
		if strings.Contains(r, "LEFT OUT") {
			out++
		}
	}
	slices.SortFunc(ends, time.Time.Compare)
	var b strings.Builder
	for _, e := range ends {
		fmt.Fprintf(&b, "\n  %s", w.rounds[e])
	}
	w.t.Logf("PROBE ROUNDS, %s at %s: %d seen, %d left out for a question%s", how, at(w.began), len(ends), out, b.String())
}
