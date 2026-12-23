package config

// The config's seam: the hash a start records, where its config is kept, and what
// changed since.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EnvVar carries the hash into the session, in the settings file's env, so
// the binding records it at SessionStart.
const EnvVar = "SKEIN_CONFIG"

// ErrNotStarted is an agent no start recorded a config for: unread, never
// "the same".
var ErrNotStarted = errors.New("no start recorded a config")

var hashOK = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Record keeps e as the config project's agent was started with, under
// its hash, with the names of the flags the runtime passed, where it says
// them (G-052): a row of the fleet's database, kept by the Engine. A name is
// never a value (R6), and a word that is not a flag's name is refused. The
// start calls it, before the launch.
func Record(ctx context.Context, d paths.Dirs, e Effective, flags ...string) error {
	name := e.Agent
	if name == "" {
		return errors.New("an instance's config is recorded under its own name, which run gives it")
	}
	for _, f := range flags {
		if !flagOK.MatchString(f) {
			return fmt.Errorf("%q is not a flag's name, and a start keeps names alone", f)
		}
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return put(ctx, d, spec.ConfigRow{Project: e.Project, Agent: name, Kind: spec.ConfigEffective, Key: e.Hash, Body: b,
		At: time.Now().UTC(), Started: true, Flags: flags})
}

// flagOK is a flag's name: a dash or two and a lowercase word, with no
// room for a value.
var flagOK = regexp.MustCompile(`^--?[a-z][a-z0-9-]*$`)

// Started is the config project's agent was last started with.
// ErrNotStarted where no start kept one; any other error is unread.
func Started(ctx context.Context, d paths.Dirs, project, agent string) (Effective, error) {
	c, err := kept(ctx, d, project, agent, "", "")
	if errors.Is(err, spec.ErrNoConfig) {
		return Effective{}, fmt.Errorf("%w for %s: nothing started it through skein yet", ErrNotStarted, agent)
	}
	if err != nil {
		return Effective{}, err
	}
	return effectiveOf(c.Key, c.Body)
}

// Stored is the config kept under hash for project's agent.
func Stored(ctx context.Context, d paths.Dirs, project, agent, hash string) (Effective, error) {
	if !hashOK.MatchString(hash) {
		return Effective{}, fmt.Errorf("%q is not a config hash", hash)
	}
	c, err := kept(ctx, d, project, agent, spec.ConfigEffective, hash)
	if err != nil {
		return Effective{}, err
	}
	return effectiveOf(hash, c.Body)
}

// effectiveOf is the config b holds, kept under hash.
func effectiveOf(hash string, b []byte) (Effective, error) {
	var e Effective
	if err := json.Unmarshal(b, &e); err != nil {
		return Effective{}, fmt.Errorf("config %s: %w", hash, err)
	}
	if e.Schema != Schema {
		return Effective{}, fmt.Errorf("config %s is schema %d, and this build reads %d", hash, e.Schema, Schema)
	}
	return e, nil
}
