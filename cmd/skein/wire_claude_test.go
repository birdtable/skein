package main

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The binary wires each of Claude's capabilities beyond its port, so a
// command that asks spec.Wired for one under claude's name gets it.
//
// What it costs when this fails: the command that needs the missing one
// refuses with "not registered" on every machine, though Claude is there.
func TestClaudeWiresEveryRuntimeCapability(t *testing.T) {
	const name = "claude"
	for what, get := range map[string]func() (any, error){
		"settings":          func() (any, error) { return spec.Wired.RuntimeSettings(name) },
		"MCP definitions":   func() (any, error) { return spec.Wired.RuntimeMCP(name) },
		"session list":      func() (any, error) { return spec.Wired.RuntimeSessions(name) },
		"setup environment": func() (any, error) { return spec.Wired.RuntimeEnv(name) },
		"stand-down words":  func() (any, error) { return spec.Wired.RuntimeStandDown(name) },
		"config homes":      func() (any, error) { return spec.Wired.RuntimeHomes(name) },
		"home trust":        func() (any, error) { return spec.Wired.RuntimeTrust(name) },
		"session opener":    func() (any, error) { return spec.Wired.RuntimeOpen(name) },
		"runtime": func() (any, error) {
			_, err := spec.Wired.Runtime(name).Maker.Make(nil, nil, nil).Start(spec.StartSpec{})
			if errors.Is(err, spec.ErrNotRegistered) {
				return nil, err
			}
			return nil, nil
		},
		"settings report": func() (any, error) {
			_, _, err := spec.Wired.Runtime(name).Doctor.HomeSettings(t.TempDir())
			return nil, err
		},
	} {
		t.Run(what, func(t *testing.T) {
			if _, err := get(); err != nil {
				t.Errorf("claude's %s is not wired: %v", what, err)
			}
		})
	}
}
