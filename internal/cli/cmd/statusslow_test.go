package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// noContexts is engineReads whose read of the transcripts gives no answer.
type noContexts struct{ engineReads }

func (noContexts) Contexts(context.Context, spec.ContextsAsk) ([]spec.ContextReading, error) {
	return nil, errors.New("no answer within 2s")
}

// A round that read no context still keeps its reading: status answers from
// it, each context unread and the line that says why.
//
// What it costs when this fails: one slow transcript leaves the Engine with no
// new reading, and every status reads the fleet itself on the machine that
// was too busy to read it.
func TestAnUnreadContextKeepsTheRoundsReading(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads, EngineReadings and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	t.Cleanup(derived.Register())
	swap(t, &EngineReads, func(string) spec.EngineReads { return noContexts{} })
	readings := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return readings })
	dryRun(t, false)
	var worker atomic.Bool
	keptRound(t, p, &worker)
	r, line, code := readStatusKept(context.Background(), envDirs(t), p.file)
	if code != 0 || r.Reading == nil {
		t.Fatalf("status took no reading of the Engine's: exit %d, %v", code, line)
	}
	if !slices.ContainsFunc(r.Unread, func(u string) bool { return strings.HasPrefix(u, contextsUnreadPrefix) }) {
		t.Errorf("the reading says nothing of the contexts it did not read: %q", r.Unread)
	}
	for _, a := range r.Agents {
		if a.Context != nil {
			t.Errorf("%s's unread context reads %d", a.Name, *a.Context)
		}
	}
}

// hungHooks is armReads whose git never says where hooks run from.
type hungHooks struct{ armReads }

func (hungHooks) PointsArmed(ctx context.Context, _ string) (bool, string, error) {
	<-ctx.Done()
	return false, "", ctx.Err()
}

// A git check beside the Engine's reading that does not answer in time is
// cut off and said unread.
//
// What it costs when this fails: status waits on git for as long as a full
// processor takes; or a clone nobody checked reads as one whose pushes run
// the armed hooks.
func TestAGitCheckCutOffIsUnreadNeverArmed(t *testing.T) { //nolint:paralleltest // serial: it swaps spec.Wired's reads and keptGitWithin
	p := newProject(t, parkRoster)
	p.mainClone(t)
	t.Cleanup(spec.Wired.SetHookReads(hungHooks{}))
	swap(t, &keptGitWithin, 200*time.Millisecond)
	f, code := load(envDirs(t), p.file)
	if f == nil {
		t.Fatal(code)
	}
	spent, cancel := context.WithDeadline(context.Background(), time.Now())
	defer cancel()
	for _, c := range []struct {
		ctx context.Context
		why string
	}{
		{context.Background(), "git did not answer within 200ms"},
		{spent, "no time was left to ask git"},
	} {
		var r StatusReport
		markKeptGit(c.ctx, envDirs(t), f, &r)
		want := "whether each clone's pushes run the armed hooks: " + c.why
		if !slices.Contains(r.Unread, want) || len(r.Unarmed) != 0 {
			t.Errorf("unread %q, unarmed %q; want %q and no clone named", r.Unread, r.Unarmed, want)
		}
	}
}

// staleReadings answers with the reading a round kept, as old as age.
type staleReadings struct {
	*keptReadings
	age time.Duration
}

func (s staleReadings) Reading(ctx context.Context, project string) (spec.EngineReading, error) {
	r, err := s.keptReadings.Reading(ctx, project)
	r.At, r.Stale = fleetNow().Add(-s.age), true
	return r, err
}

// A reading past 15 s is read live, and answers only where the live read
// hangs: status then says the reading's age first, and that it was not read
// live. One past two minutes never answers.
//
// What it costs when this fails: on a loaded machine status waits half a
// minute on its own read with a reading 40 s old in hand; or it hands on an
// old one where it could have read the fleet, or as if it were the fleet now.
func TestAReadingOverARoundAnswersOnlyForALiveReadThatHangs(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReadings, liveStatus, liveWithin and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	t.Cleanup(derived.Register())
	readings := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return readings })
	dryRun(t, false)
	var worker atomic.Bool
	keptRound(t, p, &worker)
	status := func(age time.Duration) (StatusReport, string) {
		t.Helper()
		swap(t, &EngineReadings, func(string) ReadingRows { return staleReadings{readings, age} })
		r, line, code := readStatusKept(context.Background(), envDirs(t), p.file)
		if code != 0 || len(line) != 1 {
			t.Fatalf("status over a reading %s old: exit %d, %q", age, code, line)
		}
		return r, line[0]
	}

	swap(t, &liveWithin, time.Minute) // the live read ends, however loaded the machine
	if r, line := status(40 * time.Second); r.Reading != nil || !strings.HasSuffix(line, " old, past 15s: read live") {
		t.Errorf("a live read that ends: reading %+v, %q", r.Reading, line)
	}

	swap(t, &liveWithin, 200*time.Millisecond)
	cut := make(chan struct{}, 1)
	swap(t, &liveStatus, func(ctx context.Context, _ paths.Dirs, _ string) (StatusReport, int) {
		<-ctx.Done()
		cut <- struct{}{}
		return StatusReport{}, 1
	})
	r, line := status(40 * time.Second)
	if r.Reading == nil || len(r.Agents) == 0 || !strings.HasPrefix(line, "the fleet, as the Engine read it 40") || !strings.HasSuffix(line, " ago; a live read did not end within 200ms") {
		t.Errorf("a live read that hangs: reading %+v, %d agents, %q", r.Reading, len(r.Agents), line)
	}
	<-cut // told to stop, and stopped

	swap(t, &liveStatus, func(ctx context.Context, _ paths.Dirs, _ string) (StatusReport, int) {
		if _, bounded := ctx.Deadline(); bounded {
			t.Error("a live read with no reading to fall back on is cut off")
		}
		return StatusReport{}, 0
	})
	if r, line := status(3 * time.Minute); r.Reading != nil || !strings.HasSuffix(line, " old, past 15s: read live") {
		t.Errorf("a reading past two minutes: reading %+v, %q", r.Reading, line)
	}
}

// A live read cut off is no report, and says nothing of its own: what is
// unread is the cut's.
//
// What it costs when this fails: a fleet nobody read is said to be whole, or
// status answers from the Engine's reading under an error that no config home
// could be read.
func TestALiveReadCutOffIsNoReportAndNoError(t *testing.T) { //nolint:paralleltest // serial: it captures the output
	p := newProject(t, parkRoster)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, code := capture(t, func() int { _, code := ReadStatus(ctx, envDirs(t), p.file); return code })
	if code == 0 || strings.Contains(out, "error") {
		t.Errorf("a live read cut off: exit %d, %q", code, out)
	}
}

// A full processor, on which neither the fleet's own read nor git answers:
// status still has its report within answerWithin, from the reading the Engine
// has, young or over a round old, says how old it is, and says what git did not.
// The bounds are added up on a clock of the test's own, so a loaded machine
// takes none of them.
//
// What it costs when this fails: a person or a lead asks what runs, and waits
// 27 s on the machine that is too busy to say, beside an Engine that knows.
func TestAStatusAnswersInTimeOnAFullProcessor(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReadings, liveStatus, spec.Wired's reads and con.DryRun()
	p := newProject(t, parkRoster)
	p.mainClone(t)
	p.worktree(t, "builder")
	t.Cleanup(derived.Register())
	readings := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return readings })
	dryRun(t, false)
	var worker atomic.Bool
	keptRound(t, p, &worker)
	t.Cleanup(spec.Wired.SetHookReads(hungHooks{}))
	swap(t, &liveStatus, func(ctx context.Context, _ paths.Dirs, _ string) (StatusReport, int) {
		<-ctx.Done()
		return StatusReport{}, 1
	})
	if most := answerWithin + runtimeWithin; most > 3*time.Second {
		t.Errorf("status may take %s, want 3s at most", most)
	}
	d := envDirs(t)
	for _, c := range []struct {
		name string
		age  time.Duration
		says string
	}{
		{"a young reading", 5 * time.Second, "the fleet, as the Engine read it 5s ago"},
		{"one over a round old", 40 * time.Second, "the fleet, as the Engine read it 41.5s ago; a live read did not end within 1.5s"},
	} {
		swap(t, &EngineReadings, func(string) ReadingRows { return agedReadings{readings, c.age} })
		synctest.Test(t, func(t *testing.T) {
			var r StatusReport
			var line []string
			var code int
			answered := make(chan struct{})
			go func() {
				defer close(answered)
				r, line, code = readStatusKept(context.Background(), d, p.file)
			}()
			<-time.After(answerWithin)
			synctest.Wait()
			select {
			case <-answered:
			default:
				t.Errorf("%s: status has no report after %s", c.name, answerWithin)
				<-answered
			}
			if code != 0 || r.Reading == nil || len(r.Agents) == 0 || !slices.Equal(line, []string{c.says}) {
				t.Errorf("%s: exit %d, reading %+v, %d agents, %q, want %q", c.name, code, r.Reading, len(r.Agents), line, c.says)
			}
			if !slices.ContainsFunc(r.Unread, func(u string) bool { return strings.Contains(u, "armed hooks: git did not answer within ") }) {
				t.Errorf("%s: nothing says that git did not answer: %q", c.name, r.Unread)
			}
		})
	}
}

// agedReadings is staleReadings by the Engine's own word on what is stale.
type agedReadings struct {
	*keptReadings
	age time.Duration
}

func (a agedReadings) Reading(ctx context.Context, project string) (spec.EngineReading, error) {
	r, err := a.keptReadings.Reading(ctx, project)
	r.At, r.Stale = fleetNow().Add(-a.age), a.age > spec.ReadingStaleAfter
	return r, err
}
