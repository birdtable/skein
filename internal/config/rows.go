package config

// Where a start's configs are kept: rows of the fleet's database, which the
// Engine's one writer keeps (spec.ConfigRows), never a file. The runtime is
// handed its own files (settings.json, mcp.json); these are what skein reads
// back.

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Rows is a program's way to the configs of the fleets under a state
// folder.
type Rows func(state string) (spec.ConfigRows, error)

var wired atomic.Pointer[Rows] //nolint:gochecknoglobals // wired once at start, as the bindings' store is

// Use wires r as the program's configs.
func Use(r Rows) { wired.Store(&r) }

// errUnwired is every call of a program that wired no configs.
var errUnwired = errors.New("the configs have no store: the program wired none (config.Use)")

// errNoState is a Dirs with no state folder.
var errNoState = errors.New("skein's state folder is not known")

// wait is how long one read of a config waits for its answer; a write
// waits spec.EngineWriteWait, as the first write to a fleet makes its
// database.
const wait = 2 * time.Second

// rows is the configs under d's state folder, or why there are none.
func rows(d paths.Dirs) (spec.ConfigRows, error) {
	if d.State == "" {
		return nil, errNoState
	}
	r := wired.Load()
	if r == nil {
		return nil, errUnwired
	}
	return (*r)(d.State)
}

// put keeps c under d's state folder.
func put(ctx context.Context, d paths.Dirs, c spec.ConfigRow) error {
	r, err := rows(d)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, spec.EngineWriteWait)
	defer cancel()
	return r.PutConfig(ctx, c)
}

// kept is the config of project's agent of kind under key, or, with kind
// and key both "", the one it was last started with: spec.ErrNoConfig
// where there is none, as where no Engine has ever run, so nothing was
// kept; any other error is unread.
func kept(ctx context.Context, d paths.Dirs, project, agent, kind, key string) (spec.ConfigRow, error) {
	r, err := rows(d)
	if err != nil {
		return spec.ConfigRow{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var c spec.ConfigRow
	if kind == "" && key == "" {
		c, err = r.StartedConfig(ctx, project, agent)
	} else {
		c, err = r.Config(ctx, project, agent, kind, key)
	}
	if errors.Is(err, spec.ErrEngineNeverRan) {
		return spec.ConfigRow{}, spec.ErrNoConfig
	}
	return c, err
}

// KeepVersion keeps body, a configuration version's record, as project's
// agent's version id.
func KeepVersion(ctx context.Context, d paths.Dirs, project, agent, id string, body []byte) error {
	return put(ctx, d, spec.ConfigRow{Project: project, Agent: agent, Kind: spec.ConfigVersion, Key: id, Body: body, At: time.Now().UTC()})
}

// Version is the record of project's agent's configuration version id:
// spec.ErrNoConfig where none is kept.
func Version(ctx context.Context, d paths.Dirs, project, agent, id string) ([]byte, error) {
	c, err := kept(ctx, d, project, agent, spec.ConfigVersion, id)
	return c.Body, err
}

// MoveAgent gives every config of project's agent from to agent to, for a
// rename.
func MoveAgent(ctx context.Context, d paths.Dirs, project, from, to string) error {
	r, err := rows(d)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return r.MoveConfigs(ctx, project, from, to)
}
