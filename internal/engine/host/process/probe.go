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
		wait = min(wait, p.fleet(ctx, fl))
	}
	return max(wait, time.Second)
}

// fleet is round for fl's probes alone.
func (p *prober) fleet(ctx context.Context, fl spec.EngineFleet) time.Duration {
	wait := probeLook
	probes, err := p.c.Probes(fl.Name)
	if err != nil {
		p.once("%s's probes are not run: %v", fl.Name, err)
		return wait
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
		if ctx.Err() != nil { // the engine is stopping
			return wait
		}
		if err != nil {
			p.once("%s's probe %s: %v", fl.Name, pr.Name, err)
			continue
		}
		wait = min(wait, left)
	}
	return wait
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
	st, err := kept(ctx, record, project, pr.Name)
	if err != nil {
		return 0, err
	}
	key, at := project+"/"+pr.Name, p.now().UTC()
	if left := pr.Every - at.Sub(st.LastRun); !st.LastRun.IsZero() && left > 0 {
		p.last[key] = st.LastRun
		return left, nil
	}
	res := p.c.ProbeRun(ctx, pr.ProbeCmd)
	if err := ctx.Err(); err != nil { // the engine is stopping: the run says nothing
		return 0, err
	}
	p.last[key] = at
	st, begins := ran(st, res, at)
	// Kept before the agent is told: a failure told and not kept would be told
	// again each run.
	if err := record.PutProbe(ctx, project, st); err != nil {
		return 0, fmt.Errorf("its run is not kept, so nobody is told: %w", err)
	}
	switch {
	case begins:
		if err := p.begun(ctx, record, fl, pr, st); err != nil {
			return 0, err
		}
	case res.Outcome == spec.ProbeUnread && (st.Unread == 1 || st.Unread == probeUnreadAgain):
		said(p.c.Say)("%s's probe %s could not be read, %d in a row: %s", project, pr.Name, st.Unread, st.Why)
		p.wrote(ctx, project, spec.LedgerProbeUnread, at, pr.Name+": "+st.Why)
	}
	return pr.Every, nil
}

// kept is what record keeps of project's probe name, the state of one never
// run where it keeps none.
func kept(ctx context.Context, record spec.ProbeRecord, project, name string) (spec.ProbeState, error) {
	states, err := record.Probes(ctx, project)
	if err != nil {
		return spec.ProbeState{}, fmt.Errorf("its record can't be read, so it is not run: %w", err)
	}
	for _, s := range states {
		if s.Name == name {
			return s, nil
		}
	}
	return spec.ProbeState{Name: name}, nil
}

// ran is st after the run at at that ended as res, and whether that run
// begins a failure.
func ran(st spec.ProbeState, res spec.ProbeResult, at time.Time) (spec.ProbeState, bool) {
	st.LastRun = at
	switch res.Outcome {
	case spec.ProbeFailed:
		begins := st.FailingSince.IsZero()
		if begins {
			st.FailingSince = at
		}
		st.Code, st.Output, st.Unread, st.Why = res.Code, res.Output, 0, ""
		return st, begins
	case spec.ProbePassed:
		return spec.ProbeState{Name: st.Name, LastRun: at}, false
	default:
		st.Unread, st.Why = st.Unread+1, res.Why
		return st, false
	}
}

// begun tells pr's agent of the failure st begins, writes it in the ledger
// and wakes the agent. One not told is kept as not failing, so the next run
// tells it.
func (p *prober) begun(ctx context.Context, record spec.ProbeRecord, fl spec.EngineFleet, pr spec.Probe, st spec.ProbeState) error {
	project := fl.Name
	if err := p.tell(ctx, project, pr, st); err != nil {
		st.FailingSince = time.Time{}
		if perr := record.PutProbe(ctx, project, st); perr != nil {
			return fmt.Errorf("its failure is not told (%w), and will not be: %w", err, perr)
		}
		return fmt.Errorf("its failure is not told, and the next run tries again: %w", err)
	}
	p.wrote(ctx, project, spec.LedgerProbeFailed, st.LastRun, pr.Name+" exited "+strconv.Itoa(st.Code))
	p.wake(ctx, fl, pr)
	return nil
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
	p.waking.Go(func() {
		if err := p.c.Wake(ctx, fl, pr.Agent); err != nil {
			said(p.c.Say)("%s's probe %s told %s, and did not wake it: %v", fl.Name, pr.Name, pr.Agent, err)
		}
	})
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
		said(p.c.Say)("%s's history does not say %s of %s: %v", project, action, reason, err)
	}
}
