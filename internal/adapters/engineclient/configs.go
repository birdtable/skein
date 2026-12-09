package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.ConfigRows = Client{}

// PutConfig is spec.ConfigRows': c kept by its fleet's one writer.
func (c Client) PutConfig(ctx context.Context, row spec.ConfigRow) error {
	return c.write(ctx, spec.EngineConfigPutPath, spec.ConfigOf(row))
}

// Config is spec.ConfigRows': agent's config of kind under key in project,
// spec.ErrNoConfig where there is none. A socket that does not answer is
// unread, never none.
func (c Client) Config(ctx context.Context, project, agent, kind, key string) (spec.ConfigRow, error) {
	return c.config(ctx, spec.EngineConfigAsk{Contract: spec.DoorVersion, Project: project, Agent: agent, Kind: kind, Key: key})
}

// StartedConfig is spec.ConfigRows': the config agent was last started
// with, spec.ErrNoConfig where no start kept one.
func (c Client) StartedConfig(ctx context.Context, project, agent string) (spec.ConfigRow, error) {
	return c.config(ctx, spec.EngineConfigAsk{Contract: spec.DoorVersion, Project: project, Agent: agent})
}

func (c Client) config(ctx context.Context, ask spec.EngineConfigAsk) (spec.ConfigRow, error) {
	body, err := json.Marshal(ask)
	if err != nil {
		return spec.ConfigRow{}, err
	}
	var got spec.EngineConfig
	if err := c.call(ctx, http.MethodPost, spec.EngineConfigReadPath, body, &got); err != nil {
		return spec.ConfigRow{}, err
	}
	if err := contract(got.Contract); err != nil {
		return spec.ConfigRow{}, err
	}
	if !got.Found {
		return spec.ConfigRow{}, spec.ErrNoConfig
	}
	return got.Config, nil
}

// MoveConfigs is spec.ConfigRows': from's configs become to's, by the
// fleet's one writer.
func (c Client) MoveConfigs(ctx context.Context, project, from, to string) error {
	return c.write(ctx, spec.EngineConfigMovePath, spec.EngineBindingMove{Contract: spec.DoorVersion, Project: project, From: from, To: to})
}
