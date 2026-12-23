package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// doctor counts the agents' calls of the forge in the last hour, REST, GraphQL and what
// made something each apart, says what it leaves out, and names what it could not read
// rather than count it as none.
//
// What it costs when this fails: GitHub refuses a login's comments while doctor shows
// room, and nobody sees which limit it is.
func TestDoctorCountsTheForgesCreatesApart(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment, and it wires the build's event source
	p := newProject(t, dispatchRoster)
	d := envDirs(t)
	if _, err := registry.Register(d, "acme", p.file, time.Now()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	call := func(api string, write, create bool) spec.SpoolEvent {
		return spec.SpoolEvent{Project: "acme", Agent: "hub", TS: now.Add(-time.Minute), Kind: event.ForgeCall, Src: event.SrcForge,
			Data: map[string]any{event.KeyForgeAPI: api, event.KeyForgeWrite: write, event.KeyForgeCreate: create}}
	}
	rows := lateRows{events: []spec.SpoolEvent{call(spec.ForgeREST, false, false), call(spec.ForgeREST, true, false), call(spec.ForgeGraphQL, true, true)}}
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return rows }))
	f := readForgeHour(d, now)
	if f == nil || f.REST != 2 || f.GraphQL != 1 || f.Creates != 1 || len(f.Unread) != 0 {
		t.Fatalf("the hour's calls = %+v", f)
	}
	if line := forgeHourLine(*f); !strings.Contains(line, "2 REST, 1 GraphQL; 1 of them made something") || !strings.Contains(line, "skein's own are not counted") {
		t.Errorf("doctor says %q", line)
	}
	rows = lateRows{unread: "no answer within 5s"}
	if f := readForgeHour(d, now); f == nil || !strings.Contains(forgeHourLine(*f), "not read: acme: no answer within 5s") {
		t.Errorf("with the calls unread: %+v", f)
	}
}
