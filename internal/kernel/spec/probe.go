package spec

import (
	"context"
	"fmt"
	"time"
)

// A ProbeCmd is one run of a machine's [[probe]]: its argv, whole, where no
// shell reads it, the folder it runs in and the time it has.
type ProbeCmd struct {
	Name    string
	Argv    []string
	Dir     string
	Timeout time.Duration
}

// A Probe is one probe as the Engine runs it for a fleet: its command, the
// roster agent told when it fails and how long lies between two runs.
type Probe struct {
	ProbeCmd
	Agent string
	Every time.Duration
}

// ProbeOutcome is how a probe's run ended, a closed list.
type ProbeOutcome string

// The outcomes. ProbeUnread is every end that says nothing of what the probe
// checks: a program not found, a timeout, output past its cap, a run refused.
// It tells no agent (R9: a broken check tells nothing about the agent).
const (
	ProbePassed ProbeOutcome = "passed"
	ProbeFailed ProbeOutcome = "failed"
	ProbeUnread ProbeOutcome = "unread"
)

// A ProbeResult is a run's outcome. Code is the exit of a failed run; Output
// is what it wrote, capped and redacted, and Why the cause of an unread.
type ProbeResult struct {
	Outcome ProbeOutcome
	Code    int
	Output  string
	Why     string
}

// A ProbeRun runs a probe once and never blocks past its timeout: the
// adapter's RunProbe, or a test's recording fake.
type ProbeRun func(ctx context.Context, c ProbeCmd) ProbeResult

// A ProbeState is what the fleet's database keeps of one probe between
// runs, so a restart neither repeats a run nor skips one and a failure
// told once is not told again while it lasts.
type ProbeState struct {
	Name string `json:"name"`
	// LastRun is when the probe last ran, whatever came of it: the run is
	// due Every after it.
	LastRun time.Time `json:"last_run"`
	// FailingSince is the run that began the failure episode now on, the
	// zero time while the last run that read anything passed. An unread run
	// says nothing of the check, so it neither begins nor ends an episode.
	FailingSince time.Time `json:"failing_since,omitzero"`
	// Code and Output are the exit and the capped, redacted words of the
	// episode's latest failed run.
	Code   int    `json:"code,omitempty"`
	Output string `json:"output,omitempty"`
	// Unread is how many runs in a row could not be read, and Why the cause
	// of the last; both clear when a run reads.
	Unread int    `json:"unread,omitempty"`
	Why    string `json:"why,omitempty"`
}

// Check is what s lacks to be kept, nil when nothing.
func (s ProbeState) Check() error {
	if s.Name == "" || s.LastRun.IsZero() || s.Unread < 0 {
		return fmt.Errorf("a probe's state names the probe and the time it last ran: %+v", s)
	}
	return nil
}

// ProbeRecord holds each project's probe states.
type ProbeRecord interface { //nolint:iface // a port: database/store fills it and the Engine's prober calls it, outside spec
	// PutProbe records s, replacing the state of the probe of its name. A
	// state that fails Check is refused.
	PutProbe(ctx context.Context, project string, s ProbeState) error
	// Probes are project's states, by name. A record that cannot be read is
	// an error, never a record with no states (R5).
	Probes(ctx context.Context, project string) ([]ProbeState, error)
}
