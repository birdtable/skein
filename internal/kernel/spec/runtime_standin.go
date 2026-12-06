package spec

// A runtime's capabilities with no lookup at the call (#844): the commands
// that sit at their surface-lines budgets reach a capability in the line
// that uses it, and one nobody registered fails there, by name, as
// RuntimeSettings and the rest refuse it.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// Runtime is every capability of the runtime called name, "" for the one
// registered, for a command that reads no roster. A capability that is not
// registered, or a name that picks no runtime, is a stand-in that fails with
// ErrNotRegistered, naming the runtime and the capability, where it is
// called: a settings or MCP write returns the error, the session list names
// every home unread and unlisted, so nothing starts (R4, R5), a setup
// carries neither a program nor a setting, and a stand-down has no words, so
// the hook tells nothing.
func (l *Launchers) Runtime(name string) RuntimeCaps {
	l.mu.Lock()
	defer l.mu.Unlock()
	if name == "" && len(l.runtimes) == 1 {
		for n := range l.runtimes {
			name = n
		}
	}
	c := l.runtimes[name]
	if c.Settings == nil {
		c.Settings = standIn(name, "settings")
	}
	if c.MCP == nil {
		c.MCP = standIn(name, "MCP definitions")
	}
	if c.Sessions == nil {
		c.Sessions = standIn(name, "session list")
	}
	if c.Env == nil {
		c.Env = standIn(name, "setup environment")
	}
	if c.StandDown == nil {
		c.StandDown = standIn(name, "stand-down words")
	}
	if c.Homes == nil {
		c.Homes = standIn(name, "config homes")
	}
	if c.Trust == nil {
		c.Trust = standIn(name, "home trust")
	}
	if c.Maker == nil {
		c.Maker = standIn(name, "runtime")
	}
	if c.Doctor == nil {
		c.Doctor = standIn(name, "settings report")
	}
	if c.Open == nil {
		c.Open = standIn(name, "session opener")
	}
	if c.Plugin == nil {
		c.Plugin = standIn(name, "plugin")
	}
	return c
}

// standIn is the capability what of the runtime called name, which nobody
// registered.
func standIn(name, what string) missingRuntime {
	return missingRuntime{fmt.Errorf("the runtime %q's %s: %w", name, what, ErrNotRegistered)}
}

// missingRuntime stands in for a capability nobody registered: each call
// fails with err, or reads nothing and says so.
type missingRuntime struct{ err error }

// SettingsFile writes nothing and fails with the stand-in's error.
func (m missingRuntime) SettingsFile(SettingsSpec) ([]byte, error) { return nil, m.err }

// MCPFile writes nothing and fails with the stand-in's error.
func (m missingRuntime) MCPFile([]string, map[string]json.RawMessage) ([]byte, error) {
	return nil, m.err
}

// ParseMCPDefs reads nothing and fails with the stand-in's error.
func (m missingRuntime) ParseMCPDefs([]byte) (map[string]json.RawMessage, error) { return nil, m.err }

// List reads no home: each is unread and unlisted, with why, and with no
// home the why alone, so a start waits on it (R4).
func (m missingRuntime) List(_ context.Context, _ Liveness, homes []Home) SessionListing {
	why := []string{m.err.Error()}
	if len(homes) > 0 {
		why = why[:0]
		for _, h := range homes {
			why = append(why, h.Label+": "+m.err.Error())
		}
	}
	return SessionListing{Unread: why, NoList: slices.Clone(why)}
}

// Program names no program.
func (missingRuntime) Program() string { return "" }

// EnvSettings carries no setting.
func (missingRuntime) EnvSettings() []string { return nil }

// StandDownWords say nothing, so the hook tells nothing (R9).
func (missingRuntime) StandDownWords() string { return "" }

// StandDownBlock blocks nothing.
func (missingRuntime) StandDownBlock() Reply { return Reply{} }
