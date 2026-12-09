package observe

import (
	"errors"
	"io/fs"
	"regexp"

	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A ConfigReader reads the configuration version an agent's start kept
// under id (configrecord.Stored in the agent's config folder), which the
// wiring fills, so this package names no folder.
type ConfigReader func(agent, id string) (configrecord.Config, error)

// A StartedConfig is the config a live agent's session started with: the
// SKEIN_CONFIG id its binding holds and the version stored under it, or
// why it is unread (R5), never "" when Config is not read.
type StartedConfig struct {
	ID     string
	Config configrecord.Config
	Unread string
}

// startedID is a configuration version's id, 16 hex. A binding from
// before them holds a 12-hex config hash, which this build does not read.
var startedID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Started is the config each of live started with, by agent: read from
// its binding (b, or why it could not be read in unbound) and the version
// stored under the binding's id. Nothing here is compared with the
// roster's config now.
func Started(live []string, b map[string]*spec.Binding, unbound map[string]error, read ConfigReader) map[string]StartedConfig {
	out := make(map[string]StartedConfig, len(live))
	for _, agent := range live {
		out[agent] = startedOf(agent, b[agent], unbound[agent], read)
	}
	return out
}

func startedOf(agent string, b *spec.Binding, berr error, read ConfigReader) StartedConfig {
	switch {
	case berr != nil:
		return StartedConfig{Unread: "its binding could not be read: " + berr.Error()}
	case b == nil:
		return StartedConfig{Unread: "it has no binding"}
	case b.Config == "":
		return StartedConfig{Unread: "the session's start passed no SKEIN_CONFIG"}
	case !startedID.MatchString(b.Config):
		return StartedConfig{ID: b.Config, Unread: "its SKEIN_CONFIG " + b.Config + " is not a configuration version, and only one is read"}
	case read == nil:
		return StartedConfig{ID: b.Config, Unread: "the stored configs: no reader"}
	}
	c, err := read(agent, b.Config)
	if err != nil {
		why := err.Error()
		if errors.Is(err, fs.ErrNotExist) {
			why = "it is not stored"
		}
		return StartedConfig{ID: b.Config, Unread: "the config it started with: " + why}
	}
	return StartedConfig{ID: b.Config, Config: c}
}
