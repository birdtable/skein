package spec

import (
	"context"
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
