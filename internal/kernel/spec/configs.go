package spec

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// The kinds of config an agent's start keeps: its effective config, under
// the 12-hex hash SKEIN_CONFIG carries, and its configuration version,
// under the 16-hex id over the version's parts.
const (
	ConfigEffective = "effective"
	ConfigVersion   = "version"
)

// ErrNoConfig is a config no start kept: for StartedConfig, an agent no
// start recorded a config for.
var ErrNoConfig = errors.New("no start kept that config")

// A ConfigRow is one config an agent's start kept: its Kind and Key, and
// Body, its JSON as the config packages write it. Started marks the
// effective config the agent was last started with, and Flags are the
// names of the flags its runtime was passed then, never a value (R6).
type ConfigRow struct {
	Project string          `json:"project"`
	Agent   string          `json:"agent"`
	Kind    string          `json:"kind"`
	Key     string          `json:"key"`
	Body    json.RawMessage `json:"body"`
	At      time.Time       `json:"at"`
	Started bool            `json:"started,omitempty"`
	Flags   []string        `json:"flags,omitempty"`
}

// ConfigRows are the configs a fleet's starts kept, in its database.
// PutConfig keeps c, in place of a row of the same agent, kind and key, and
// where c is Started marks it the one the agent was last started with;
// Config reads one by its agent, kind and key, and StartedConfig the one an
// agent was last started with, Started and its Flags set, each ErrNoConfig
// where there is none, any other error unread, never none; MoveConfigs
// gives every config of agent from to agent to, refused where to has one. A
// row the record would not keep is ErrRefusedRow, and leaves nothing
// written.
type ConfigRows interface { //nolint:iface // port: the store implements it and the door and facts/configrecord call it, outside this package
	PutConfig(ctx context.Context, c ConfigRow) error
	Config(ctx context.Context, project, agent, kind, key string) (ConfigRow, error)
	StartedConfig(ctx context.Context, project, agent string) (ConfigRow, error)
	MoveConfigs(ctx context.Context, project, from, to string) error
}

// StartedConfigLister is the rows that answer every agent's StartedConfig at
// once. An agent whose config is not kept, which StartedConfig fails on, is a
// row with its At zero: unread, never left out. A list that cannot be read is
// an error, never an empty list.
type StartedConfigLister interface { //nolint:iface // port: the store implements it and the Engine calls it, outside this package
	StartedConfigs(ctx context.Context, project string) ([]ConfigRow, error)
}

// A fleet's ConfigRows on skein-engine's socket: POST EngineConfigPutPath
// keeps an EngineConfig, POST EngineConfigReadPath answers the one an
// EngineConfigAsk names, and with no kind nor key the one its agent was
// last started with, Found false where there is none, and POST
// EngineConfigMovePath moves an agent's as an EngineBindingMove says.
const (
	EngineConfigPutPath  = "/config/put"
	EngineConfigReadPath = "/config/read"
	EngineConfigMovePath = "/config/move"
)

// EngineConfig is a ConfigRow on the socket: Found is false in a read's
// answer where there is none.
type EngineConfig struct {
	Contract int       `json:"contract"`
	Found    bool      `json:"found,omitempty"`
	Config   ConfigRow `json:"config"`
}

// EngineConfigAsk names a config of agent Agent of the fleet Project by
// Kind and Key, or, both empty, the one it was last started with.
type EngineConfigAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Agent    string `json:"agent"`
	Kind     string `json:"kind,omitempty"`
	Key      string `json:"key,omitempty"`
}

// ConfigOf is c on the socket, carrying the contract.
func ConfigOf(c ConfigRow) EngineConfig {
	return EngineConfig{Contract: DoorVersion, Found: true, Config: c}
}
