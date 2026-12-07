package spec

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// fakeRuntime has every capability, each saying it is the fake's.
type fakeRuntime struct{}

func (fakeRuntime) SettingsFile(SettingsSpec) ([]byte, error) { return []byte("fake"), nil }
func (fakeRuntime) MCPFile([]string, map[string]json.RawMessage) ([]byte, error) {
	return []byte("fake"), nil
}
func (fakeRuntime) ParseMCPDefs([]byte) (map[string]json.RawMessage, error) { return nil, nil }
func (fakeRuntime) List(context.Context, Liveness, []Home) SessionListing {
	return SessionListing{Unread: []string{"fake"}}
}
func (fakeRuntime) Program() string       { return "fake" }
func (fakeRuntime) EnvSettings() []string { return []string{"FAKE"} }

// A runtime's capability is found by the name it registered, and one nobody
// registered is refused with ErrNotRegistered, naming the runtime and the
// capability, never a nil the caller would call. It registers on a Launchers of
// its own, not the process's Wired, so a second run in one process (-count,
// -shuffle) does not find its own runtime already there.
//
// What it costs when this fails: a build without the runtime panics on a nil
// capability, or refuses without saying which runtime it was asked for.
func TestARuntimeCapabilityNobodyWiredIsRefusedByName(t *testing.T) {
	const wired, nobody = "fake-3177", "nobody"
	f, reg := fakeRuntime{}, new(Launchers)
	if err := reg.AddRuntime(wired, RuntimeCaps{Settings: f, MCP: f, Sessions: f, Env: f}); err != nil {
		t.Fatal(err)
	}
	if err := reg.AddRuntime(wired, RuntimeCaps{}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a runtime registered twice: %v", err)
	}
	caps := []struct {
		what string
		get  func(name string) (any, error)
	}{
		{"settings", func(n string) (any, error) { return reg.RuntimeSettings(n) }},
		{"MCP definitions", func(n string) (any, error) { return reg.RuntimeMCP(n) }},
		{"session list", func(n string) (any, error) { return reg.RuntimeSessions(n) }},
		{"setup environment", func(n string) (any, error) { return reg.RuntimeEnv(n) }},
	}
	for _, c := range caps {
		t.Run(c.what, func(t *testing.T) {
			if got, err := c.get(wired); err != nil || got != (fakeRuntime{}) {
				t.Errorf("registered: %v, %v", got, err)
			}
			_, err := c.get(nobody)
			want := `the runtime "nobody"'s ` + c.what + ": not registered"
			if !errors.Is(err, ErrNotRegistered) || err.Error() != want {
				t.Errorf("unregistered: %v, want %q", err, want)
			}
		})
	}
}
