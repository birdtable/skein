package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SendLog checks spec.SendLog: a send is counted before it is recorded, one
// over the limit or past the window is not held, and each project, agent and
// receiver is counted alone.
func SendLog(t *testing.T, factory func(*testing.T) spec.SendLog) {
	t.Helper()
	l := factory(t)
	at := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	count := func(project, agent, to string, after time.Duration, want int) {
		t.Helper()
		n, err := l.CountSend(t.Context(), spec.SendCount{
			Project: project, Agent: agent, To: to, At: at.Add(after), Window: 10 * time.Minute, Limit: 2,
		})
		if err != nil || n != want {
			t.Errorf("%s/%s to %s at +%v: %d before it (%v), want %d", project, agent, to, after, n, err, want)
		}
	}
	count("acme", "hub", "lead", 0, 0)
	count("acme", "hub", "lead", time.Minute, 1)
	count("acme", "hub", "lead", 2*time.Minute, 2) // at the limit, so not recorded
	count("acme", "hub", builder, 2*time.Minute, 0)
	count("acme", "lead", "hub", 2*time.Minute, 0)
	count("tidy", "hub", "lead", 2*time.Minute, 0)
	count("acme", "hub", "lead", 10*time.Minute, 1) // the first has left the window
}

// WaitRecord checks spec.WaitRecord: a wait is held until removed, asking
// twice holds one, they come back oldest first, each project's alone, and a
// wait that fails Check is refused.
func WaitRecord(t *testing.T, factory func(*testing.T) spec.WaitRecord) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	at, who := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC), builder
	run := spec.Wait{Agent: who, Repo: "acme/shop", Run: "77", Since: at, Until: at.Add(4 * time.Hour), Created: at.Add(-time.Hour)}
	ref := spec.Wait{Agent: who, Repo: "acme/shop", Ref: "v0.3.0", Since: at.Add(-time.Minute), Until: at.Add(time.Hour)}
	held := func(project string, want ...spec.Wait) {
		t.Helper()
		got, err := r.Waits(ctx, project)
		if err != nil || !slices.EqualFunc(got, want, sameWait) {
			t.Errorf("%s holds %+v (%v), want %+v", project, got, err, want)
		}
	}
	held("acme")
	longer := run
	longer.Until = at.Add(6 * time.Hour)
	for _, w := range []spec.Wait{run, ref, longer} {
		if err := r.PutWait(ctx, "acme", w); err != nil {
			t.Fatal(err)
		}
	}
	held("acme", ref, longer)
	held("tidy")
	for range 2 {
		if err := r.RemoveWait(ctx, "acme", ref); err != nil {
			t.Fatal(err)
		}
	}
	held("acme", longer)
	both := run
	both.Ref = "main"
	if err := r.PutWait(ctx, "acme", both); err == nil {
		t.Error("a wait on both a run and a ref was recorded")
	}
	held("acme", longer)
}

func sameWait(a, b spec.Wait) bool {
	return a.Same(b) && a.Since.Equal(b.Since) && a.Until.Equal(b.Until) && a.Created.Equal(b.Created)
}

// Kept is a SendLog, a WaitRecord, a MachineRoom (room.go), an EngineRuns and a JobHistory (jobruns.go) in memory,
// for the tests of what uses them, one call at a time. Down, when set, is the error every call ends on.
type Kept struct {
	Down error

	sends map[[3]string][]time.Time
	waits map[string][]spec.Wait
	looks map[string]time.Time
	shown map[string]map[string]spec.AgentShown // by fleet, then agent
	room  []spec.RoomHolding
	runs  []spec.EngineRun
	sizes []spec.DatabaseSize

	upkeep []spec.UpkeepSettings // upkeepsettings.go

	jobRuns  []spec.JobRun
	projects []spec.ProjectEntry

	accounts map[string][]spec.AccountWindow // accountwindows.go
}

// CountSend is spec.SendLog's.
func (k *Kept) CountSend(_ context.Context, c spec.SendCount) (int, error) {
	if k.Down != nil {
		return 0, k.Down
	}
	key := [3]string{c.Project, c.Agent, c.To}
	in := slices.DeleteFunc(k.sends[key], func(t time.Time) bool { return c.At.Sub(t) >= c.Window || t.After(c.At) })
	n := len(in)
	if n < c.Limit {
		in = append(in, c.At)
	}
	if k.sends == nil {
		k.sends = map[[3]string][]time.Time{}
	}
	k.sends[key] = in
	return n, nil
}

// PutWait is spec.WaitRecord's.
func (k *Kept) PutWait(_ context.Context, project string, w spec.Wait) error {
	if err := errors.Join(k.Down, w.Check()); err != nil {
		return err
	}
	if k.waits == nil {
		k.waits = map[string][]spec.Wait{}
	}
	all := append(slices.DeleteFunc(k.waits[project], w.Same), w)
	slices.SortStableFunc(all, func(a, b spec.Wait) int { return a.Since.Compare(b.Since) })
	k.waits[project] = all
	return nil
}

// RemoveWait is spec.WaitRecord's.
func (k *Kept) RemoveWait(_ context.Context, project string, w spec.Wait) error {
	if k.Down != nil {
		return k.Down
	}
	k.waits[project] = slices.DeleteFunc(k.waits[project], w.Same)
	return nil
}

// Waits is spec.WaitRecord's.
func (k *Kept) Waits(_ context.Context, project string) ([]spec.Wait, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	return slices.Clone(k.waits[project]), nil
}

// The made-up names DatabaseSizes's rows carry.
const (
	sizedFleet   = "fleet-acme"
	sizedMachine = "machine"
	elsewhere    = "other"
)

// DatabaseSizes checks spec.DatabaseSizes: a database's size is one row a
// day, a measure taken again that day writes over it, the rows come back by
// database and the oldest day first, from since's day on and each
// machine's alone, an unread size reads back unread, and a size the record
// would not keep is ErrRefusedRow.
func DatabaseSizes(t *testing.T, factory func(*testing.T) spec.DatabaseSizes) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	next := day.AddDate(0, 0, 1)
	put := func(s spec.DatabaseSize) {
		t.Helper()
		if err := r.PutDatabaseSize(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	first := spec.DatabaseSize{Machine: givenOn, Database: sizedFleet, Day: day, MeasuredAt: day.Add(time.Hour), Bytes: 100}
	again := spec.DatabaseSize{Machine: givenOn, Database: sizedFleet, Day: day, MeasuredAt: day.Add(2 * time.Hour), Bytes: 150}
	later := spec.DatabaseSize{Machine: givenOn, Database: sizedFleet, Day: next, MeasuredAt: next, Bytes: 250}
	unread := spec.DatabaseSize{Machine: givenOn, Database: sizedMachine, Day: day, MeasuredAt: day, Unread: "permission denied"}
	away := spec.DatabaseSize{Machine: elsewhere, Database: sizedMachine, Day: day, MeasuredAt: day, Bytes: 9}
	for _, s := range []spec.DatabaseSize{later, first, again, unread, away} {
		put(s)
	}
	sizes := func(since time.Time, want ...spec.DatabaseSize) {
		t.Helper()
		got, err := r.DatabaseSizes(ctx, givenOn, since)
		if err != nil || !slices.EqualFunc(got, want, sameSize) {
			t.Errorf("from %s: %+v (%v), want %+v", since, got, err, want)
		}
	}
	sizes(day, again, later, unread)
	sizes(next.Add(time.Hour), later)
	for _, bad := range []spec.DatabaseSize{
		{Machine: givenOn, Database: sizedMachine, Day: day.Add(time.Hour), MeasuredAt: day, Bytes: 1},
		{Machine: givenOn, Database: sizedMachine, Day: day, MeasuredAt: day, Bytes: -1},
		{Machine: givenOn, Database: sizedMachine, Day: day, MeasuredAt: day, Bytes: 3, Unread: "gone"},
		{Database: sizedMachine, Day: day, MeasuredAt: day},
	} {
		if err := r.PutDatabaseSize(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("%+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	sizes(day, again, later, unread)
}

func sameSize(a, b spec.DatabaseSize) bool {
	return a.Machine == b.Machine && a.Database == b.Database && a.Day.Equal(b.Day) && a.MeasuredAt.Equal(b.MeasuredAt) &&
		a.Bytes == b.Bytes && a.Unread == b.Unread
}

// PutDatabaseSize is spec.DatabaseSizes'.
func (k *Kept) PutDatabaseSize(_ context.Context, s spec.DatabaseSize) error {
	if err := errors.Join(k.Down, s.Check()); err != nil {
		return err
	}
	k.sizes = slices.DeleteFunc(k.sizes, func(o spec.DatabaseSize) bool {
		return o.Machine == s.Machine && o.Database == s.Database && o.Day.Equal(s.Day)
	})
	k.sizes = append(k.sizes, s)
	return nil
}

// DatabaseSizes is spec.DatabaseSizes'.
func (k *Kept) DatabaseSizes(_ context.Context, machine string, since time.Time) ([]spec.DatabaseSize, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	from := spec.SizeDay(since)
	out := slices.DeleteFunc(slices.Clone(k.sizes), func(s spec.DatabaseSize) bool { return s.Machine != machine || s.Day.Before(from) })
	slices.SortFunc(out, func(a, b spec.DatabaseSize) int {
		if a.Database != b.Database {
			if a.Database < b.Database {
				return -1
			}
			return 1
		}
		return a.Day.Compare(b.Day)
	})
	return out, nil
}
