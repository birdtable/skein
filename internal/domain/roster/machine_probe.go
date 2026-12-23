package roster

// [[probe]]: a command the Engine runs on a timer and tells an agent about
// only when it fails, so a check that passes costs no model turn. The
// machine's owner writes the command; a roster only has the agent it names.

import (
	"fmt"
	"strings"
	"time"
)

// Probe is one [[probe]]. Command is an argv list, never a shell line, Every
// a time of at least MinProbeEvery, Agent the roster agent told when the
// command exits non-zero, Timeout how long it may run, DefaultProbeTimeout
// unset and never past Every.
type Probe struct {
	Name    string   `toml:"name"`
	Command []string `toml:"command"`
	Every   string   `toml:"every"`
	Agent   string   `toml:"agent"`
	Timeout string   `toml:"timeout"`
}

// The probe's limits: the least time between two runs, and the time a run
// has when [[probe]] timeout is unset.
const (
	MinProbeEvery       = time.Minute
	DefaultProbeTimeout = 30 * time.Second
)

// Interval is how often the probe runs, 0 where Every is not a time.
func (p Probe) Interval() time.Duration {
	d, err := time.ParseDuration(p.Every)
	if err != nil {
		return 0
	}
	return d
}

// Limit is how long a run may take: Timeout, else DefaultProbeTimeout
// held to Every.
func (p Probe) Limit() time.Duration {
	if d, err := time.ParseDuration(p.Timeout); err == nil && d > 0 {
		return d
	}
	return min(DefaultProbeTimeout, p.Interval())
}

// checkProbes is what is wrong with [[probe]], one error a fault.
func (c Machine) checkProbes() []error {
	var errs []error
	seen := map[string]bool{}
	for i, p := range c.Probes {
		at := fmt.Sprintf("probe[%d]", i)
		if p.Name != "" {
			at = "probe " + p.Name
		}
		switch {
		case strings.TrimSpace(p.Name) == "":
			errs = append(errs, fmt.Errorf("%s: name is empty; each probe is told apart by its name", at))
		case seen[p.Name]:
			errs = append(errs, fmt.Errorf("%s: the name is used twice", at))
		}
		seen[p.Name] = true
		if len(p.Command) == 0 || strings.TrimSpace(p.Command[0]) == "" {
			errs = append(errs, fmt.Errorf("%s: command is empty; it is a list of the program and its arguments, never a shell line", at))
		}
		if strings.TrimSpace(p.Agent) == "" {
			errs = append(errs, fmt.Errorf("%s: agent is empty; it names the roster agent told when the command fails", at))
		}
		every, err := time.ParseDuration(p.Every)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: every %q is not a time like 10m", at, p.Every))
		case every < MinProbeEvery:
			errs = append(errs, fmt.Errorf("%s: every is %s, and a probe runs at most once in %s", at, p.Every, MinProbeEvery))
		}
		if p.Timeout != "" {
			t, err := time.ParseDuration(p.Timeout)
			switch {
			case err != nil || t <= 0:
				errs = append(errs, fmt.Errorf("%s: timeout %q is not a time like 30s", at, p.Timeout))
			case every > 0 && t > every:
				errs = append(errs, fmt.Errorf("%s: timeout %s is past every %s, so a run could overlap the next", at, p.Timeout, p.Every))
			}
		}
	}
	return errs
}
