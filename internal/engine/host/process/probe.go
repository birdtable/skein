package process

// The probes: a machine's [[probe]] commands, run by the Engine on a timer
// with no model turn. A probe that passes says nothing; one that fails tells
// its agent once, until it has passed again. The fleet's database keeps each
// one's last run, so a restart neither repeats a run nor skips one.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ProbeLine is the ledger line after head on machine's chain that says
// action of a probe of project's at at, and why.
type ProbeLine func(head spec.Head, machine, project, action string, at time.Time, reason string) ([]byte, error)

// probeLook is the longest the probes' loop sleeps, so a probe added to
// machine.toml, or a fleet newly owned, is run within it.
const probeLook = time.Minute

// The unread runs in a row that are written in the ledger: the first, and
// the one that says the probe is broken and not merely unlucky.
const probeUnreadAgain = 3

// probing runs each owned fleet's probes as they come due until ctx ends,
// asleep between them. Without c.Probes, c.ProbeRun or what the Host's
// delivery needs it returns at once.
func (f *Fleets) probing(ctx context.Context, c Config, now func() time.Time) {
	if c.Probes == nil || c.ProbeRun == nil || !hostsHere(c) {
		return
	}
	p := newProber(f, c, now)
	defer p.waking.Wait()
	for {
		t := time.NewTimer(p.round(ctx))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// A prober runs the owned fleets' probes.
type prober struct {
	f   *Fleets
	c   Config
	now func() time.Time
	// last is when each probe last ran, by fleet and name, so a fleet's
	// database is opened for a probe only once it is due.
	last map[string]time.Time
	// said is each fault already said, so a lasting one is said once.
	said map[string]bool
	// waking is the wakes under way.
	waking sync.WaitGroup
}

func newProber(f *Fleets, c Config, now func() time.Time) *prober {
	return &prober{f: f, c: c, now: now, last: map[string]time.Time{}, said: map[string]bool{}}
}

// round runs every probe due and is how long until the next is, at most
// probeLook.
func (p *prober) round(ctx context.Context) time.Duration {
	wait := probeLook
	for _, fl := range p.f.Owned() {
		probes, err := p.c.Probes(fl.Name)
		if err != nil {
			p.once("%s's probes are not run: %v", fl.Name, err)
			continue
		}
		for _, pr := range probes {
			if ctx.Err() != nil {
				return wait
			}
			key := fl.Name + "/" + pr.Name
			if last, ok := p.last[key]; ok {
				if left := pr.Every - p.now().Sub(last); left > 0 {
					wait = min(wait, left)
					continue
				}
			}
			left, err := p.run(ctx, fl, pr)
			if err != nil {
				p.once("%s's probe %s: %v", fl.Name, pr.Name, err)
				continue
			}
			wait = min(wait, left)
		}
	}
	return max(wait, time.Second)
}

// once says a fault the first time it is met.
func (p *prober) once(format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	if !p.said[line] {
		p.said[line] = true
		said(p.c.Say)("%s", line)
	}
}

// run runs fl's probe pr where its record says it is due, keeps what
// came of it and tells its agent where a failure begins; it is how long until
// pr is due again. A record that can't be read or written runs nothing and
// tells nobody (R9).
func (p *prober) run(ctx context.Context, fl spec.EngineFleet, pr spec.Probe) (time.Duration, error) {
	project := fl.Name
	db, err := p.f.Rows(ctx, project)
	if err != nil {
		return 0, err
	}
	record, ok := db.(spec.ProbeRecord)
	if !ok {
		return 0, fmt.Errorf("the database keeps no probe's runs, so it is not run")
	}
	states, err := record.Probes(ctx, project)
	if err != nil {
		return 0, fmt.Errorf("its record can't be read, so it is not run: %w", err)
	}
	st := spec.ProbeState{Name: pr.Name}
	for _, s := range states {
		if s.Name == pr.Name {
			st = s
		}
	}
	key, at := project+"/"+pr.Name, p.now().UTC()
	if left := pr.Every - at.Sub(st.LastRun); !st.LastRun.IsZero() && left > 0 {
		p.last[key] = st.LastRun
		return left, nil
	}
	res := p.c.ProbeRun(ctx, pr.ProbeCmd)
	if ctx.Err() != nil { // the engine is stopping: the run says nothing
		return pr.Every, nil
	}
	st.LastRun, p.last[key] = at, at
	begins := res.Outcome == spec.ProbeFailed && st.FailingSince.IsZero()
	switch res.Outcome {
	case spec.ProbeFailed:
		if begins {
			st.FailingSince = at
		}
		st.Code, st.Output, st.Unread, st.Why = res.Code, res.Output, 0, ""
	case spec.ProbePassed:
		st = spec.ProbeState{Name: pr.Name, LastRun: at}
	default:
		st.Unread, st.Why = st.Unread+1, res.Why
	}
	// Kept before the agent is told: a failure told and not kept would be told
	// again each run.
	if err := record.PutProbe(ctx, project, st); err != nil {
		return 0, fmt.Errorf("its run is not kept, so nobody is told: %w", err)
	}
	switch {
	case begins:
		if err := p.tell(ctx, project, pr, st); err != nil {
			st.FailingSince = time.Time{} // the next run tells it
			if perr := record.PutProbe(ctx, project, st); perr != nil {
				return 0, fmt.Errorf("its failure is not told (%w), and will not be: %w", err, perr)
			}
			return 0, fmt.Errorf("its failure is not told, and the next run tries again: %w", err)
		}
		p.wrote(ctx, project, spec.LedgerProbeFailed, at, pr.Name+" exited "+strconv.Itoa(st.Code))
		p.wake(ctx, fl, pr)
	case res.Outcome == spec.ProbeUnread && (st.Unread == 1 || st.Unread == probeUnreadAgain):
		said(p.c.Say)("%s's probe %s could not be read, %d in a row: %s", project, pr.Name, st.Unread, st.Why)
		p.wrote(ctx, project, spec.LedgerProbeUnread, at, pr.Name+": "+st.Why)
	}
	return pr.Every, nil
}

// note is what pr's agent is told of its failure st: as much of the end of
// the output as the inbox holds of one note.
func note(pr spec.Probe, st spec.ProbeState) string {
	text := fmt.Sprintf("probe %s (%s) exited %d at %s, and says nothing more until it has passed.", pr.Name,
		strings.Join(pr.Argv, " "), st.Code, st.FailingSince.Format("15:04Z"))
	const said, cut = " Its output:\n", "...\n"
	switch room := spec.InboxMaxText - len(text) - len(said); {
	case st.Output == "":
		text += " It wrote nothing."
	case len(st.Output) <= room:
		text += said + st.Output
	case room > len(cut):
		text += said + cut + strings.ToValidUTF8(st.Output[len(st.Output)-room+len(cut):], "")
	}
	if len(text) > spec.InboxMaxText { // an argv too long for a note
		text = strings.ToValidUTF8(text[:spec.InboxMaxText], "")
	}
	return text
}

// wake has pr's agent woken for the note held for it, off the loop: a wake
// starts a session, and the other probes do not wait for it.
func (p *prober) wake(ctx context.Context, fl spec.EngineFleet, pr spec.Probe) {
	if p.c.Wake == nil {
		return
	}
	p.waking.Add(1)
	go func() {
		defer p.waking.Done()
		if err := p.c.Wake(ctx, fl, pr.Agent); err != nil {
			said(p.c.Say)("%s's probe %s told %s, and did not wake it: %v", fl.Name, pr.Name, pr.Agent, err)
		}
	}()
}

// tell puts the note of pr's failure st into its agent's inbox, by the Host's
// delivery.
func (p *prober) tell(ctx context.Context, project string, pr spec.Probe, st spec.ProbeState) error {
	h := hosted{Fleets: p.f, machine: p.c.Machine, state: p.c.State, inbox: p.c.Inbox, now: p.now}
	_, err := h.Deliver(ctx, project, spec.HostMessage{ID: "probe-" + pr.Name + "-" + strconv.FormatInt(st.FailingSince.Unix(), 10),
		From: "skein", To: pr.Agent, Text: note(pr, st)})
	return err
}

// wrote adds a probe's line to project's ledger; one not written is said.
func (p *prober) wrote(ctx context.Context, project, action string, at time.Time, reason string) {
	if p.c.ProbeLine == nil {
		return
	}
	rows, err := p.f.Rows(ctx, project)
	if err == nil {
		db, ok := rows.(spec.Store)
		if !ok {
			return
		}
		var head spec.Head
		var line []byte
		if head, err = db.Head(ctx, p.c.Machine); err == nil {
			if line, err = p.c.ProbeLine(head, p.c.Machine, project, action, at, reason); err == nil {
				_, err = db.Append(ctx, line)
			}
		}
	}
	if err != nil {
		said(p.c.Say)("%s's ledger does not say %s of %s: %v", project, action, reason, err)
	}
}
