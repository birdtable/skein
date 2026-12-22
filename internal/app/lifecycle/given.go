package lifecycle

// What a Host is given of an agent's configuration: the version id a start
// of it would keep, and the effective config itself.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Given is e as a Host is given it at at: its configuration version's id,
// as Record would keep it, and e as JSON.
func (r *Recorder) Given(ctx context.Context, e config.Effective, at time.Time) (spec.GivenConfig, error) {
	p := r.runtime(ctx, e.Runtime)
	in, err := r.inputs(e, p.part)
	if err != nil {
		return spec.GivenConfig{}, fmt.Errorf("%s's configuration version: %w", e.Agent, err)
	}
	eff, err := json.Marshal(e)
	if err != nil {
		return spec.GivenConfig{}, fmt.Errorf("%s's configuration: %w", e.Agent, err)
	}
	return spec.GivenConfig{Agent: e.Agent, Version: roster.VersionID(roster.ForCaps(in, p.caps)), Effective: eff, At: at}, nil
}

// GivenAll is Given of each of es. A running instance read from the machine
// has no config of its own, only its name, and is left out.
func (r *Recorder) GivenAll(ctx context.Context, es []config.Effective, at time.Time) ([]spec.GivenConfig, error) {
	rows := make([]spec.GivenConfig, 0, len(es))
	for _, e := range es {
		if e.Runtime == "" {
			continue
		}
		row, err := r.Given(ctx, e, at)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}
