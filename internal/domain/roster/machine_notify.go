package roster

// [notify]: where the operator is told, and when.

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// MachineNotify is [notify].
type MachineNotify struct {
	// Ntfy is a topic URL on an ntfy server the person runs, reached over
	// the tailnet: https://box.example.com/skein behind tailscale serve.
	Ntfy string `toml:"ntfy"`
	// StallAfter is how long an instruction may go with no tool step, or a
	// working step with no event, before it is stalled. Default 15m.
	StallAfter string `toml:"stall_after"`
	// WaitAfter is how long an agent may wait on a person before the
	// operator is pushed. Default 10m.
	WaitAfter string `toml:"wait_after"`
	// HeldAfter is how long a note may wait in an agent's inbox before its
	// sender and its lead are told it has not arrived. Default 5m.
	HeldAfter string `toml:"held_after"`
	// TurnRetryGap is how long after a turn the runtime ended on an API
	// error, not the account's limit, before skein continues it. Default 2m.
	TurnRetryGap string `toml:"turn_retry_gap"`
	// TurnRetries is how many failed turns in a row skein continues before
	// the agent's lead is told instead; 0 continues none. Default 3.
	TurnRetries *int `toml:"turn_retries"`
	// QuietAfter is how long an agent may sit idle at its prompt while it
	// holds live work, an open ticket or unsaved work in its folder, before
	// its lead is told. Default 30m.
	QuietAfter string `toml:"quiet_after"`
	// LimitResumeAfter is how long after the reset of the account's limit
	// that ended an agent's turn before skein continues it. Default 5m.
	LimitResumeAfter string `toml:"limit_resume_after"`
}

// The defaults of [notify]'s turn_retry_gap and turn_retries.
const (
	DefaultTurnRetryGap = 2 * time.Minute
	DefaultTurnRetries  = 3
)

// DefaultQuietAfter is [notify] quiet_after unset.
const DefaultQuietAfter = 30 * time.Minute

// DefaultLimitResumeAfter is [notify] limit_resume_after unset.
const DefaultLimitResumeAfter = 5 * time.Minute

// ResumeAfterDuration is [notify] limit_resume_after,
// DefaultLimitResumeAfter when unset.
func (n *MachineNotify) ResumeAfterDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.LimitResumeAfter); err == nil && d > 0 {
			return d
		}
	}
	return DefaultLimitResumeAfter
}

// QuietDuration is [notify] quiet_after, DefaultQuietAfter when unset.
func (n *MachineNotify) QuietDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.QuietAfter); err == nil && d > 0 {
			return d
		}
	}
	return DefaultQuietAfter
}

// check is what is wrong with [notify].
func (n MachineNotify) check() []error {
	var errs []error
	if n.Ntfy != "" {
		u, err := url.Parse(n.Ntfy)
		switch {
		case err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Trim(u.Path, "/") == "":
			errs = append(errs, fmt.Errorf("notify.ntfy %q is not a topic URL like https://box.example.com/skein", n.Ntfy))
		case u.Hostname() == "ntfy.sh":
			errs = append(errs, fmt.Errorf("notify.ntfy is on ntfy.sh's public server, where the topic name is the only lock and the messages name the fleet's agents: run one on the tailnet"))
		case u.User != nil:
			errs = append(errs, fmt.Errorf("notify.ntfy holds a login, and skein holds no credential (R6): let the tailnet be the lock"))
		}
	}
	if n.TurnRetries != nil && *n.TurnRetries < 0 {
		errs = append(errs, fmt.Errorf("notify.turn_retries %d is below 0: 0 continues no failed turn", *n.TurnRetries))
	}
	for k, v := range map[string]string{"stall_after": n.StallAfter, "wait_after": n.WaitAfter, "held_after": n.HeldAfter, "turn_retry_gap": n.TurnRetryGap, "quiet_after": n.QuietAfter, "limit_resume_after": n.LimitResumeAfter} {
		if v == "" {
			continue
		}
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("notify.%s %q is not a time like 15m", k, v))
		}
	}
	return errs
}

// HeldDuration is [notify] held_after, 5 minutes when unset.
func (n *MachineNotify) HeldDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.HeldAfter); err == nil && d > 0 {
			return d
		}
	}
	return 5 * time.Minute
}

// RetryGapDuration is [notify] turn_retry_gap, DefaultTurnRetryGap when
// unset.
func (n *MachineNotify) RetryGapDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.TurnRetryGap); err == nil && d > 0 {
			return d
		}
	}
	return DefaultTurnRetryGap
}

// RetryCount is [notify] turn_retries, DefaultTurnRetries when unset.
func (n *MachineNotify) RetryCount() int {
	if n != nil && n.TurnRetries != nil && *n.TurnRetries >= 0 {
		return *n.TurnRetries
	}
	return DefaultTurnRetries
}

// Durations are [notify]'s times, each its default when unset: stall_after
// 15 minutes and wait_after 10.
func (n *MachineNotify) Durations() (stall, wait time.Duration) {
	stall, wait = 15*time.Minute, 10*time.Minute
	if n == nil {
		return stall, wait
	}
	if d, err := time.ParseDuration(n.StallAfter); err == nil && d > 0 {
		stall = d
	}
	if d, err := time.ParseDuration(n.WaitAfter); err == nil && d > 0 {
		wait = d
	}
	return stall, wait
}

// NotifyURL is [notify]'s operator channel address, "" for none.
func (c Machine) NotifyURL() string {
	if c.Notify == nil {
		return ""
	}
	return c.Notify.Ntfy
}
