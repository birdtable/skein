package config

// D29's detection: the hash a session started with, from SKEIN_CONFIG in
// its binding, against the hash the roster resolves to now, and which
// fields changed. Nothing here acts on it.

import (
	"context"
	"fmt"
)

// A Drift is one agent's config at its start against now.
type Drift struct {
	Started string   `json:"started"`
	Now     string   `json:"now"`
	Changes []Change `json:"changes"`
	// Unread says why the fields could not be compared: the started
	// config is not stored, or the agent no longer resolves.
	Unread string `json:"unread,omitempty"`
}

// Changed is whether the agent runs an older config.
func (d Drift) Changed() bool { return d.Started != "" && d.Now != "" && d.Started != d.Now }

// Fields are the changed fields' names, each with what it takes.
func (d Drift) Fields() []string {
	out := make([]string, 0, len(d.Changes))
	for _, c := range d.Changes {
		out = append(out, fmt.Sprintf("%s (%s)", c.Field, c.Applies))
	}
	return out
}

// DriftOf is agent's drift in t from started, the hash its session's
// binding holds. An empty started is unread: no start recorded one.
func DriftOf(ctx context.Context, t *Tree, agent, started string) Drift {
	now, err := t.Resolve(agent)
	if err != nil {
		return Drift{Started: started, Unread: err.Error()}
	}
	d := Drift{Started: started, Now: now.Hash, Changes: []Change{}}
	if started == "" {
		d.Unread = "the session's start passed no " + EnvVar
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
	d.Changes = Diff(old, now)
	return d
}
