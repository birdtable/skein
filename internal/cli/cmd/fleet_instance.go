package cmd

import (
	"context"
	"fmt"
	"io/fs"
	"regexp"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// instanceName is a throwaway's name: <kind>-<4 hex>.
var instanceName = regexp.MustCompile(`^([a-z][a-z0-9-]*)-([0-9a-f]{4})$`)

// EngineLaunches is the client of a fleet's launches and instances on
// skein-engine's socket, which the binary wires: what a start launched and a
// run made are rows of the fleet's database, never files.
var EngineLaunches func(state string) spec.LaunchRows //nolint:gochecknoglobals // the binary's wiring, as EngineHostQueue

// launchWait bounds one call of the launches: the socket answers at once or
// is down.
const launchWait = 10 * time.Second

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

// readInstances is every instance run kept for project, by name, in one call
// where readInstance is one a name. A list that cannot be read is an error.
func readInstances(ctx context.Context, d paths.Dirs, project string) (map[string]spec.Instance, error) {
	out := map[string]spec.Instance{}
	err := launchRowsOf(ctx, d, func(ctx context.Context, rows spec.LaunchRows) error {
		l, ok := rows.(spec.InstanceLister)
		if !ok {
			return errNoLaunches
		}
		got, err := l.Instances(ctx, project)
		for _, in := range got {
			out[in.Name] = in
		}
		return err
	})
	return out, err
}

func writeInstance(d paths.Dirs, in spec.Instance) error {
	return launchRows(d, func(ctx context.Context, rows spec.LaunchRows) error { return rows.PutInstance(ctx, in) })
}

func agentState(d paths.Dirs, project, agent string) (string, error) {
	return d.Agent(project, agent)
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
