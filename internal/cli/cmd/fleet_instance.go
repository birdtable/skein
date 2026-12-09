package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// instanceName is a throwaway's name: <kind>-<4 hex>.
var instanceName = regexp.MustCompile(`^([a-z][a-z0-9-]*)-([0-9a-f]{4})$`)

// EngineLaunches is the client of a fleet's launches and instances on
// skein-engine's socket, which the binary wires: what a start launched and a
// run made are rows of the fleet's database, never files (#4488).
var EngineLaunches func(state string) spec.LaunchRows //nolint:gochecknoglobals // the binary's wiring, as EngineHostQueue

// launchWait bounds one call of the launches: the socket answers at once or
// is down.
const launchWait = 10 * time.Second

// errNoLaunches is a binary that wired no launches.
var errNoLaunches = errors.New("this skein has no client of the Engine's launches")

// launchRows calls do with the launches of d's Engine, bounded by
// launchWait, for a caller that is handed no context.
func launchRows(d paths.Dirs, do func(ctx context.Context, rows spec.LaunchRows) error) error {
	return launchRowsOf(context.Background(), d, do) //nolint:forbidigo // go.concurrency.1: bounded by launchWait; the callers hand in no context
}

// launchRowsOf is launchRows within ctx.
func launchRowsOf(ctx context.Context, d paths.Dirs, do func(ctx context.Context, rows spec.LaunchRows) error) error {
	if EngineLaunches == nil {
		return errNoLaunches
	}
	ctx, cancel := context.WithTimeout(ctx, launchWait)
	defer cancel()
	return do(ctx, EngineLaunches(d.State))
}

// readInstance is what run kept of the throwaway name, for the share it
// counts against: its parent's team.
func readInstance(ctx context.Context, d paths.Dirs, project, name string) (spec.Instance, bool) {
	var in spec.Instance
	var ok bool
	err := launchRowsOf(ctx, d, func(ctx context.Context, rows spec.LaunchRows) (err error) {
		in, ok, err = rows.Instance(ctx, project, name)
		return err
	})
	return in, err == nil && ok
}

func writeInstance(d paths.Dirs, in spec.Instance) error {
	return launchRows(d, func(ctx context.Context, rows spec.LaunchRows) error { return rows.PutInstance(ctx, in) })
}

func agentState(d paths.Dirs, project, agent string) (string, error) {
	p, err := d.Binding(project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Dir(p), nil
}

// readLaunched is the session agent's last start launched: fs.ErrNotExist
// where it launched none, and the Engine's error where it can't be read.
func readLaunched(d paths.Dirs, project, agent string) (string, error) {
	var l spec.Launch
	var ok bool
	err := launchRows(d, func(ctx context.Context, rows spec.LaunchRows) (err error) {
		l, ok, err = rows.Launch(ctx, project, agent)
		return err
	})
	switch {
	case err != nil:
		return "", err
	case !ok:
		return "", fmt.Errorf("%s has launched no session: %w", agent, fs.ErrNotExist)
	}
	return l.Session, nil
}

func writeLaunched(d paths.Dirs, project, agent, session string) error {
	return launchRows(d, func(ctx context.Context, rows spec.LaunchRows) error {
		return rows.PutLaunch(ctx, spec.Launch{Project: project, Agent: agent, Session: session, At: time.Now().UTC()})
	})
}
