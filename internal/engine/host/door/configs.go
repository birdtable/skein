package door

// The configs each agent's start kept: POST ConfigPutPath keeps one, POST
// ConfigMovePath gives an agent's to its new name, and POST ConfigReadPath
// reads one by its kind and key, or the one its agent was last started
// with, through the fleet's one writer, a row the record refuses a 400 and
// a fleet whose rows keep none a 500. Like the bindings, they need no owned
// fleet: a put makes the fleet's database where there is none, and a fleet
// with no database has no config to read.

import (
	"context"
	"errors"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The configs' paths.
const (
	ConfigPutPath  = spec.EngineConfigPutPath
	ConfigReadPath = spec.EngineConfigReadPath
	ConfigMovePath = spec.EngineConfigMovePath
)

// configMax is the most bytes a config's put may hold: an agent's whole
// config, its settings and launch flags, 70 KB and more where its deny list is
// long. 8 MiB is past any roster a person writes.
const configMax = 8 << 20

// errNoConfigs is a fleet whose rows keep no configs.
var errNoConfigs = errors.New("this fleet's database keeps no configs")

// configRoutes adds the configs' put, move and read to mux.
func configRoutes(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	writeInto(mux, into, ConfigPutPath, configMax, configHead, putConfig)
	writeInto(mux, into, ConfigMovePath, maxBody, moveHead, moveConfigs)
	askRoute(mux, k, ConfigReadPath, func(m *spec.EngineConfigAsk) *int { return &m.Contract }, configRead)
}

// configs is r's configs, or why it has none.
func configs(r Rows) (spec.ConfigRows, error) {
	c, ok := r.(spec.ConfigRows)
	if !ok {
		return nil, errNoConfigs
	}
	return c, nil
}

func configHead(m *spec.EngineConfig) (contract *int, fleet string) {
	return &m.Contract, m.Config.Project
}

func putConfig(ctx context.Context, r Rows, m *spec.EngineConfig) error {
	c, err := configs(r)
	if err != nil {
		return err
	}
	return c.PutConfig(ctx, m.Config)
}

func moveConfigs(ctx context.Context, r Rows, m *spec.EngineBindingMove) error {
	c, err := configs(r)
	if err != nil {
		return err
	}
	return c.MoveConfigs(ctx, m.Project, m.From, m.To)
}

// configRead is the config m names, or with no kind nor key the one its
// agent was last started with, Found false where there is none, or its
// fleet no database.
func configRead(ctx context.Context, k Keeper, m spec.EngineConfigAsk) (spec.EngineConfig, error) {
	none := spec.EngineConfig{Contract: spec.DoorVersion}
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return none, err
	}
	c, err := configs(rows)
	if err != nil {
		return none, err
	}
	var got spec.ConfigRow
	if m.Kind == "" && m.Key == "" {
		got, err = c.StartedConfig(ctx, m.Project, m.Agent)
	} else {
		got, err = c.Config(ctx, m.Project, m.Agent, m.Kind, m.Key)
	}
	switch {
	case errors.Is(err, spec.ErrNoConfig):
		return none, nil
	case err != nil:
		return none, err
	}
	return spec.ConfigOf(got), nil
}
