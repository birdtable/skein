package spec

import (
	"context"
	"time"
)

// The read of a fleet's tokens from skein-engine's rows, for skein usage.

// EngineUsagePath is the read's path.
const EngineUsagePath = "/usage"

// UsageAsk asks for the tokens of each agent of the fleet Project: over the
// day, from Day to To, and over the week, from Week to To, and the week's
// tokens by kind and the cache's share of its input, and each agent's
// tokens on each open item up to To.
type UsageAsk struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Day      time.Time `json:"day"`
	Week     time.Time `json:"week"`
	To       time.Time `json:"to"`
}

// AgentTokens is one agent's tokens, its sessions' and its subagents': each
// call's tokens_in, tokens_out and cache_write, cache_read left out. A call
// with one of the three unread is counted in DayUnread or WeekUnread and
// adds nothing: unread, never 0.
type AgentTokens struct {
	Agent      string `json:"agent"`
	Day        int64  `json:"day"`
	DayUnread  int64  `json:"day_unread"`
	Week       int64  `json:"week"`
	WeekUnread int64  `json:"week_unread"`
}

// KindTokens is a row of kind_tokens_v over the week: an agent's tokens by
// the kind of action that spent them; Tool names an unclassed one.
type KindTokens struct {
	Agent    string  `json:"agent"`
	Kind     string  `json:"kind"`
	Tool     string  `json:"tool,omitempty"`
	Actions  int64   `json:"actions"`
	Out      float64 `json:"out_tokens"`
	In       float64 `json:"in_tokens"`
	InUnread int64   `json:"in_unread"`
}

// CacheUse is a row of cache_efficiency_v over the week: the share of an
// agent's input on a model that the cache served. Efficiency is nil where no
// call's counts were read, and ModelDiffers nil where no call recorded the
// model it asked for.
type CacheUse struct {
	Agent        string   `json:"agent"`
	Model        string   `json:"model"`
	Calls        int64    `json:"calls"`
	UnreadCalls  int64    `json:"unread_calls"`
	Efficiency   *float64 `json:"efficiency"`
	ModelDiffers *bool    `json:"model_differs"`
}

// ItemTokens is one agent's tokens on one open work item, every call the
// record gives the item, for its per_item budget; UnreadCalls add nothing.
type ItemTokens struct {
	Agent       string `json:"agent"`
	Item        string `json:"item"`
	Tokens      int64  `json:"tokens"`
	UnreadCalls int64  `json:"unread_calls"`
}

// FleetUsage answers it.
type FleetUsage struct {
	Agents []AgentTokens `json:"agents"`
	Kinds  []KindTokens  `json:"kinds"`
	Cache  []CacheUse    `json:"cache"`
	Items  []ItemTokens  `json:"items"`
}

// EngineUsageRows is the answer as the socket carries it.
type EngineUsageRows struct {
	Contract int        `json:"contract"`
	Usage    FleetUsage `json:"usage"`
}

// UsageRows reads a fleet's tokens from its rows.
type UsageRows interface { //nolint:iface // port: the store implements it and the door calls it, outside this package
	Usage(ctx context.Context, q UsageAsk) (FleetUsage, error)
}

// EngineUsage is the same read through skein-engine's socket: a socket that
// does not answer is ErrEngineDown.
type EngineUsage interface { //nolint:iface // port: the engine's client implements it and skein fleet usage calls it, outside this package
	Usage(ctx context.Context, q UsageAsk) (FleetUsage, error)
}
