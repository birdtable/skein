// Package startconfig is the config each start records and what changed
// since: domain/roster's Effective, kept by facts/configrecord as bytes under
// its hash.
package startconfig

import (
	"context"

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
