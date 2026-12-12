package watch

// The machine's probes: a command run on a timer by the Engine's round,
// which tells its agent only when it fails (docs/configuration.md, Probes).

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ProbeFailed is a probe's command that exited non-zero, told to its agent
// once for each failure episode: the runs from the first that failed to the
// first that passed.
const ProbeFailed = "probe failed"

// ProbeUnreadWarnAfter is how many runs in a row may read nothing before
// doctor says so.
const ProbeUnreadWarnAfter = 3

// A ProbeSpec is one probe as the round runs it: machine.toml's [[probe]]
// read, so this package never imports the machine's file.
type ProbeSpec struct {
	Name    string
	Argv    []string
	Every   time.Duration
	Timeout time.Duration
	Agent   string
	Dir     string
}

// ProbeWiring is what a round of probes reads and writes: whether the roster
// names an agent, the fleet's record, the runner and the ledger (nil: no
// lines).
type ProbeWiring struct {
	Known  func(agent string) bool
	Record spec.ProbeRecord
	Run    spec.ProbeRun
	Ledger spec.LedgerAppender
}

// A ProbeNote is one ledger line a round owes: the probe's name, the line's
// action and its reason.
type ProbeNote struct {
	Agent, Action, Reason string
}

// ProbeRound runs each probe that is due, as the fleet's record says, and
// returns the findings to tell and writes the ledger lines through led. It runs only
// where the round applies: a dry run runs nothing.
//
// A probe is due Every after its last run, whatever came of it, or at once
// with no state. A pass tells nobody and clears the episode. A failure
// begins an episode where none is on, and the finding is produced each
// round the episode lasts, so notice.Round remembers who was told and tells
// nobody twice; the next pass re-arms it. A changed exit code is not a new
// episode. A run that reads nothing (a program missing, a timeout, a refused
// run) fails open (R9): it wakes nobody, leaves the episode as it was and
// counts toward doctor's warning. A record that cannot be read or written
// runs nothing it cannot keep, so it neither repeats a run each round nor
// tells twice.
func ProbeRound(ctx context.Context, project string, specs []ProbeSpec, w ProbeWiring, now time.Time) []Finding {
	known, rec, run, led := w.Known, w.Record, w.Run, w.Ledger
	if len(specs) == 0 || rec == nil || run == nil {
		return nil
	}
	rows, err := rec.Probes(ctx, project)
	if err != nil {
		probeLine(ctx, led, project, now, ProbeNote{Action: spec.LedgerProbeUnread, Reason: "the fleet's probe record could not be read, so no probe ran: " + err.Error()})
		return nil
	}
	var found []Finding
	for _, p := range specs {
		if !known(p.Agent) {
			continue // the roster check warns of it; nobody is told for it
		}
		st := spec.ProbeState{Name: p.Name}
		if i := slices.IndexFunc(rows, func(r spec.ProbeState) bool { return r.Name == p.Name }); i >= 0 {
			st = rows[i]
		}
		if st.LastRun.IsZero() || !now.Before(st.LastRun.Add(p.Every)) {
			next, note := probeRun(ctx, p, st, run, now)
			if err := rec.PutProbe(ctx, project, next); err != nil {
				probeLine(ctx, led, project, now, ProbeNote{Agent: p.Agent, Action: spec.LedgerProbeUnread, Reason: fmt.Sprintf("probe %s ran and its state could not be kept: %v", p.Name, err)})
				continue // not kept, so nothing told: the next round runs it again
			}
			st = next
			if note != nil {
				probeLine(ctx, led, project, now, *note)
			}
		}
		if !st.FailingSince.IsZero() {
			found = append(found, Finding{Agent: p.Agent, Kind: ProbeFailed, Since: st.FailingSince, Senders: []string{p.Agent}, Run: p.Name,
				Detail: fmt.Sprintf("probe %s (%s) exited %d at %s%s", p.Name, strings.Join(p.Argv, " "), st.Code, st.FailingSince.UTC().Format("15:04Z"), probeOutput(st.Output))})
		}
	}
	return found
}

// probeLine writes n to the ledger, where there is one.
func probeLine(ctx context.Context, led spec.LedgerAppender, project string, now time.Time, n ProbeNote) {
	if led != nil {
		_ = led.AppendLedger(ctx, project, spec.LedgerEntry{At: now, Agent: n.Agent, Action: n.Action, Reason: n.Reason}) //nolint:errcheck // a lost line is lost; the run is its own record
	}
}

// probeRun runs p once and returns the state after it, and the ledger line
// the run owes, if any.
func probeRun(ctx context.Context, p ProbeSpec, st spec.ProbeState, run spec.ProbeRun, now time.Time) (spec.ProbeState, *ProbeNote) {
	res := run(ctx, spec.ProbeCmd{Name: p.Name, Argv: p.Argv, Dir: p.Dir, Timeout: p.Timeout})
	next := spec.ProbeState{Name: p.Name, LastRun: now}
	switch res.Outcome {
	case spec.ProbePassed:
		return next, nil
	case spec.ProbeUnread:
		// read below with every outcome this build does not know
	case spec.ProbeFailed:
		next.FailingSince, next.Code, next.Output = st.FailingSince, res.Code, res.Output
		if next.FailingSince.IsZero() {
			next.FailingSince = now
			return next, &ProbeNote{Agent: p.Agent, Action: spec.LedgerProbeFailed, Reason: fmt.Sprintf("probe %s exited %d", p.Name, res.Code)}
		}
		return next, nil
	}
	// Unread, and any outcome this build does not know: nothing was read.
	next.FailingSince, next.Code, next.Output = st.FailingSince, st.Code, st.Output
	next.Unread, next.Why = st.Unread+1, res.Why
	if next.Why == "" {
		next.Why = "the run said nothing of the check"
	}
	return next, &ProbeNote{Agent: p.Agent, Action: spec.LedgerProbeUnread, Reason: fmt.Sprintf("probe %s read nothing (%d in a row): %s", p.Name, next.Unread, next.Why)}
}

// probeOutput is a failed run's words, set after the finding's first line.
func probeOutput(out string) string {
	if out = strings.TrimSpace(out); out == "" {
		return ", no output"
	}
	return ", output:\n" + out
}

// ProbesUnread are the probes whose last runs in a row, ProbeUnreadWarnAfter
// or more, read nothing, each as "name (n in a row): why", for doctor.
func ProbesUnread(rows []spec.ProbeState) []string {
	var out []string
	for _, s := range rows {
		if s.Unread >= ProbeUnreadWarnAfter {
			out = append(out, fmt.Sprintf("%s (%d runs in a row): %s", s.Name, s.Unread, s.Why))
		}
	}
	return out
}

// ProbePlanLines is the plan's line for each probe: its argv whole and when
// a round next runs it. A dry run only says it (R1); a record that cannot
// be read says so and gives no time, never "now".
func ProbePlanLines(ctx context.Context, project string, specs []ProbeSpec, rec spec.ProbeRecord) []string {
	if len(specs) == 0 {
		return nil
	}
	rows, err := rec.Probes(ctx, project)
	out := make([]string, 0, len(specs))
	for _, p := range specs {
		line := fmt.Sprintf("probe %s: %s, every %s, tells %s", p.Name, strings.Join(p.Argv, " "), p.Every, p.Agent)
		i := slices.IndexFunc(rows, func(r spec.ProbeState) bool { return r.Name == p.Name })
		switch {
		case err != nil:
			line += "; when it last ran is unread (" + err.Error() + ")"
		case i < 0:
			line += "; never ran, due at the Engine's next round"
		default:
			line += "; next due " + rows[i].LastRun.Add(p.Every).UTC().Format("15:04Z")
		}
		out = append(out, line)
	}
	return out
}

// ProbeUnreadWarnings are doctor's lines for the probes of project whose
// runs read nothing ProbeUnreadWarnAfter times in a row. A record that does
// not answer says nothing here: doctor reads the Engine's host elsewhere.
func ProbeUnreadWarnings(ctx context.Context, project string, rec spec.ProbeRecord) []string {
	rows, err := rec.Probes(ctx, project)
	if err != nil {
		return nil
	}
	var out []string
	for _, w := range ProbesUnread(rows) {
		out = append(out, "probe "+w+": see the probe.unread lines in the ledger")
	}
	return out
}
