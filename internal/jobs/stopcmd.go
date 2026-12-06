package jobs

// skein job stop, worked out below the surface: which runs a
// caller may stop, and the words for what it did, so the command only
// prints. An agent stops only its own runs, at once: its job's start line
// was the plan. A person at a terminal may stop any run, with the
// plan first and --apply to do it.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// ErrSessionID is a stop given a session id: a job is a command in its own
// process tree, not a session, and nothing is looked up for it.
var ErrSessionID = errors.New("a job is not a session: skein job stop takes a job's name, as machine.toml's [jobs] names it")

// ErrMachine is a stop that could not read machine.toml's [jobs].
var ErrMachine = errors.New("machine.toml's jobs could not be read")

// ErrNoJob is a stop of a job machine.toml does not name.
var ErrNoJob = errors.New("no such job")

// sessionID is a session id's shape: a UUID, as a runtime mints them.
var sessionID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Machine is machine.toml's [jobs] in d's config folder, none where there
// is no machine.toml.
func Machine(d paths.Dirs) (map[string]machine.Job, error) {
	p, err := machine.ConfigPath(d)
	if err != nil {
		return nil, err
	}
	c, err := machine.ReadConfig(p)
	if errors.Is(err, machine.ErrNoConfig) {
		return nil, nil
	}
	return c.Jobs, err
}

// Caller is who runs skein job stop, through get (os.Getenv): an agent's
// session names itself in SKEIN_PROJECT and SKEIN_AGENT; anything else is
// a person's terminal.
func Caller(get func(string) string) Owner {
	return Owner{Project: get("SKEIN_PROJECT"), Agent: get("SKEIN_AGENT")}
}

// StopRuns stops, or plans to stop, the runs of name's job, or of every
// job for "": an agent's own runs at once, a person's any run only with
// apply, each said in a line. It refuses a session id and a job
// machine.toml does not name, and an agent's stop of runs none of which
// are its own names whose they are (ErrNotYours). A job in a pool stops
// the runs in its pool's slots, whichever of the pool's jobs they asked
// for.
func StopRuns(ctx context.Context, d paths.Dirs, name string, who Owner, apply bool) ([]string, error) {
	all, err := Machine(d)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMachine, err)
	}
	return stopRuns(ctx, d, all, name, who, apply)
}

// stopRuns is StopRuns over all, machine.toml's [jobs] as read.
func stopRuns(ctx context.Context, d paths.Dirs, all map[string]machine.Job, name string, who Owner, apply bool) ([]string, error) {
	if sessionID.MatchString(name) {
		return nil, fmt.Errorf("%s: %w", name, ErrSessionID)
	}
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	slices.Sort(names)
	if name != "" {
		if _, ok := all[name]; !ok {
			return nil, fmt.Errorf("%w: machine.toml has no [jobs.%s]; it has %s", ErrNoJob, name, orNone(names))
		}
		names = []string{name}
	}
	var lines []string
	var refused []error
	seen := map[string]bool{}
	for _, n := range names {
		q := all[n].Queue(n) // a pool's jobs share its slots, stopped once
		if seen[q] {
			continue
		}
		seen[q] = true
		dir, err := Dir(d, q)
		if err != nil {
			return lines, err
		}
		got, err := stopJob(ctx, q, dir, all[n].Slots, who, apply)
		lines = append(lines, got...)
		if err != nil && len(got) > 0 {
			return lines, err // a stop that failed after it began
		}
		if err != nil {
			refused = append(refused, err)
		}
	}
	switch {
	case len(names) == 0:
		return nil, fmt.Errorf("%w: machine.toml names no job", ErrNoRun)
	case len(lines) == 0:
		return nil, errors.Join(refused...)
	}
	return lines, nil
}

// stopJob is StopRuns for one job: its lines, and why it stopped nothing.
func stopJob(ctx context.Context, job, dir string, slots int, who Owner, apply bool) ([]string, error) {
	var runs []Holder
	var err error
	switch {
	case who.Agent != "":
		runs, err = Stop(ctx, dir, slots, who)
	case apply:
		runs, err = StopAny(ctx, dir, slots)
	default:
		st, rerr := Read(dir, slots)
		if rerr != nil {
			return nil, rerr
		}
		runs = st.Holders
		if len(runs) == 0 {
			err = fmt.Errorf("%w: no run holds a slot of %s", ErrNoRun, job)
		}
	}
	verb := "stopped"
	if who.Agent == "" && !apply {
		verb = "would stop"
	}
	lines := make([]string, 0, len(runs))
	for _, h := range runs {
		lines = append(lines, fmt.Sprintf("%s %s slot %d: %s's %s, since %s", verb, job, h.Slot, h.Who(), h.Command, clock.HM(h.Since)))
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", job, err)
	}
	return lines, err
}

func orNone(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}
