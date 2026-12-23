// Package startconfig is the config each start records and what changed
// since: domain/roster's Effective, kept by facts/configrecord as bytes under
// its hash.
package startconfig

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// ErrNotStarted is configrecord's: an agent no start recorded a config for.
var ErrNotStarted = configrecord.ErrNotStarted

// Record keeps e as the config its agent was started with, with the names of
// the flags the runtime passed. The start calls it, before the launch.
func Record(ctx context.Context, d paths.Dirs, e roster.Effective, flags ...string) error {
	b, err := e.Encode()
	if err != nil {
		return err
	}
	return configrecord.Record(ctx, d, configrecord.Start{Project: e.Project, Agent: e.Agent, Hash: e.Hash, Body: b, Flags: flags})
}

// Started is the config project's agent was last started with.
// ErrNotStarted where no start kept one; any other error is unread.
func Started(ctx context.Context, d paths.Dirs, project, agent string) (roster.Effective, error) {
	hash, b, err := configrecord.Started(ctx, d, project, agent)
	if err != nil {
		return roster.Effective{}, err
	}
	return roster.DecodeEffective(hash, b)
}

// Changes are the fields of now, agent's config, that differ from the config
// it was last started with, Started's errors as they are. Each plan asks this
// of every running agent, and a config with a long deny list is a great many
// objects to decode, so an answer is kept: the same two configs are compared
// once in a process.
func Changes(ctx context.Context, d paths.Dirs, project, agent string, now roster.Effective) ([]roster.Change, error) {
	hash, b, err := configrecord.Started(ctx, d, project, agent)
	if err != nil {
		return nil, err
	}
	return compared.changes(hash, b, now)
}

// maxCompared is the most comparisons kept: past it they are let go of, and
// each is made again as it is asked for.
const maxCompared = 256

// comparisons keeps what Diff said of two configs.
type comparisons struct {
	mu   sync.Mutex
	by   map[[sha256.Size]byte][]roster.Change
	made int // how many were worked out, for the tests
}

var compared comparisons //nolint:gochecknoglobals // the process's memory of what it compared, guarded inside

// changes is Diff of the config in b, kept under hash, and now. The key is
// all Diff reads of either: b whole, and of now its hash and what the hash
// leaves out (Effective.Digested). A config with no hash is compared each time.
func (c *comparisons) changes(hash string, b []byte, now roster.Effective) ([]roster.Change, error) {
	parts := []string{hash, string(b), now.Hash, now.Start}
	for _, in := range now.Instructions {
		parts = append(parts, in.Level, in.Path)
	}
	key := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	c.mu.Lock()
	defer c.mu.Unlock()
	if held, ok := c.by[key]; ok && now.Hash != "" {
		return slices.Clone(held), nil
	}
	was, err := roster.DecodeEffective(hash, b)
	if err != nil {
		return nil, err
	}
	c.made++
	out := roster.Diff(was, now)
	if c.by == nil || len(c.by) >= maxCompared {
		c.by = map[[sha256.Size]byte][]roster.Change{}
	}
	c.by[key] = out
	return slices.Clone(out), nil
}

// Stored is the config kept under hash for project's agent.
func Stored(ctx context.Context, d paths.Dirs, project, agent, hash string) (roster.Effective, error) {
	b, err := configrecord.Stored(ctx, d, project, agent, hash)
	if err != nil {
		return roster.Effective{}, err
	}
	return roster.DecodeEffective(hash, b)
}

// DriftOf is agent's drift in t from started, the hash its session's binding
// holds, and which fields changed; nothing here acts on it. An empty
// started is unread: no start recorded one.
func DriftOf(ctx context.Context, t *roster.Tree, agent, started string) roster.Drift {
	now, err := t.Resolve(agent)
	if err != nil {
		return roster.Drift{Started: started, Unread: err.Error()}
	}
	d := roster.Drift{Started: started, Now: now.Hash, Changes: []roster.Change{}}
	if started == "" {
		d.Unread = "the session's start passed no " + roster.ConfigEnv
		return d
	}
	if started == now.Hash {
		return d
	}
	old, err := Stored(ctx, t.Dirs(), t.Formation.Project, agent, started)
	if err != nil {
		d.Unread = "the config it started with is not stored: " + err.Error()
		return d
	}
	d.Changes = roster.Diff(old, now)
	return d
}
