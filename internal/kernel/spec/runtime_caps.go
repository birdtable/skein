package spec

// What a runtime writes and reads for the commands beyond its port:
// the settings file a launch passes, the MCP definitions it is cut from, the
// session list of every home, and the variables and program a setup carries.
// Each is a capability the runtime registers on Wired by its name, as a
// launcher's factory is, so the commands reach it without importing the
// runtime's package (P12).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// A SettingsSpec is what goes into an agent's settings file.
type SettingsSpec struct {
	Allow, Deny []string
	// Env is the settings file's env: SKEIN_* and the subagent model, so
	// they reach a session whose launcher passes no environment.
	Env map[string]string
	// RemoteControl off writes disableRemoteControl.
	RemoteControl bool
	// StrictMCP writes disableClaudeAiConnectors, so a strict MCP set is
	// not widened by the account's connectors.
	StrictMCP bool
	// Inbound is crossSessionInbound: accept, hold or refuse, "" for
	// Claude's own.
	Inbound string
	// PluginsEnabled is the roster's allow-list of the runtime's plugins:
	// each named one on, every other one the runtime knows off. nil is
	// unset, the runtime's own; empty turns every known one off (G-528).
	PluginsEnabled []string
	// SkillsEnabled is the roster's allow-list of the skills in the
	// runtime's config home: each other one is turned off for the session.
	// nil is unset, the runtime's own; empty turns every one off.
	SkillsEnabled []string
	// ClaudeAISkills is claude_ai_skills: false turns off the account's
	// synced skills for the session, through the runtime's own switch; nil
	// and true write nothing and leave the runtime's own (G-528).
	ClaudeAISkills *bool
	// Home is the runtime's config home the session runs in, and Dir its
	// folder: where the runtime's known plugins are read. A list it can't
	// read is never written: the file comes back whole without it, with an
	// error that wraps ErrUnread and says what was left out (R5).
	Home, Dir string
}

// A SessionListing is every session the homes hold, and what could not be
// read.
type SessionListing struct {
	Reads []SessionRead
	// Unread is each home, or each source in a home, that could not be
	// read, with why. A home in it is shown as unread, never skipped.
	Unread []string
	// NoList is each home whose own list could not be read, with why, also
	// in Unread. Its records stand in for state (R5), but a session missing
	// from them may still run, so nothing starts while one is here (R4).
	NoList []string
	// NoListErrs are NoList's causes, in its order, so a list cut off by its
	// limit or by its caller's end is told from one that could not be read.
	NoListErrs []error
}

// A SettingsWriter writes a launch's settings file in the runtime's shape.
type SettingsWriter interface {
	SettingsFile(s SettingsSpec) ([]byte, error)
}

// An MCPDefiner reads the runtime's MCP definitions and writes the agent's
// set from them: each server names, a name defs lacks an error.
type MCPDefiner interface {
	MCPFile(names []string, defs map[string]json.RawMessage) ([]byte, error)
	ParseMCPDefs(b []byte) (map[string]json.RawMessage, error)
}

// A SessionLister is the session list of every home, merged. It never
// fails: a home that can't be read is in Unread (R5). alive is the process
// table's word on a record the list left out.
type SessionLister interface {
	List(ctx context.Context, alive Liveness, homes []Home) SessionListing
}

// A SetupEnv is what a setup carries for the runtime: the program its PATH
// must reach and the variables a watch must run with.
type SetupEnv interface {
	Program() string
	EnvSettings() []string
}

// RuntimeCaps are a runtime's capabilities; a nil one is not registered.
type RuntimeCaps struct {
	Settings SettingsWriter
	MCP      MCPDefiner
	Sessions SessionLister
	Env      SetupEnv
	Homes    HomeReader
	Trust    HomeTrust
	Open     SessionOpener
	// StandDown is what the hook tells a session to stand down with.
	StandDown StandDownSayer
	// Floor is the policy floor's managed file, rendered for a person to
	// install (runtime_floor.go).
	Floor FloorRenderer
	// Maker and Doctor are what fleet's commands and doctor drive and read
	// (runtime_doctor.go).
	Maker  RuntimeMaker
	Doctor Examiner
	// Plugin is the runtime's plugin, which setup writes (plugin.go).
	Plugin PluginWriter
	// StartContext reads what a start puts in the context
	// (runtime_context.go).
	StartContext StartContextReader
}

// AddRuntime registers the capabilities of the runtime called name, once.
func (l *Launchers) AddRuntime(name string, c RuntimeCaps) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if name == "" {
		return errors.New("a runtime is registered with a name")
	}
	if _, ok := l.runtimes[name]; ok {
		return fmt.Errorf("the runtime %q is registered twice", name)
	}
	if l.runtimes == nil {
		l.runtimes = map[string]RuntimeCaps{}
	}
	l.runtimes[name] = c
	return nil
}

// RuntimeSettings is the settings writer of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeSettings(name string) (SettingsWriter, error) {
	return runtimeCap(l, name, "settings", func(c RuntimeCaps) SettingsWriter { return c.Settings })
}

// RuntimeMCP is the MCP definer of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeMCP(name string) (MCPDefiner, error) {
	return runtimeCap(l, name, "MCP definitions", func(c RuntimeCaps) MCPDefiner { return c.MCP })
}

// RuntimeSessions is the session list of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeSessions(name string) (SessionLister, error) {
	return runtimeCap(l, name, "session list", func(c RuntimeCaps) SessionLister { return c.Sessions })
}

// RuntimeEnv is the setup environment of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeEnv(name string) (SetupEnv, error) {
	return runtimeCap(l, name, "setup environment", func(c RuntimeCaps) SetupEnv { return c.Env })
}

func runtimeCap[T any](l *Launchers, name, what string, pick func(RuntimeCaps) T) (T, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	got := pick(l.runtimes[name])
	if any(got) == nil {
		return got, fmt.Errorf("the runtime %q's %s: %w", name, what, ErrNotRegistered)
	}
	return got, nil
}
