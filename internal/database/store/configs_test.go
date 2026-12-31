//go:build cgo

package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet keeps each config an agent's start kept and the one it was last
// started with: a config read back whole by its kind and key, the started
// one with its flags' names, a later start in place of the earlier, a
// version kept beside them and never started, an agent with none
// ErrNoConfig, a config missing what it names refused, and a move that
// gives an agent's configs to its new name and refuses a name that has any.
//
// What it costs when this fails: the plan reads no drift where a key
// changed, config show names the wrong config an agent runs, or a rename
// leaves an agent's configs under the old name.
func TestAFleetKeepsTheConfigsEachAgentWasStartedWith(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	first := spec.ConfigRow{Project: "acme", Agent: "builder-2", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaa1",
		Body: json.RawMessage(`{"schema":1,"model":"opus"}`), At: at, Started: true, Flags: []string{"--model", "--effort"}}
	if err := w.PutConfig(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got, err := w.StartedConfig(ctx, "acme", "builder-2"); err != nil || !reflect.DeepEqual(got, first) {
		t.Errorf("builder-2's started config reads %+v %v, want %+v", got, err, first)
	}
	second := spec.ConfigRow{Project: "acme", Agent: "builder-2", Kind: spec.ConfigEffective, Key: "bbbbbbbbbbb2",
		Body: json.RawMessage(`{"schema":1,"model":"sonnet"}`), At: at.Add(time.Minute), Started: true}
	if err := w.PutConfig(ctx, second); err != nil {
		t.Fatal(err)
	}
	if got, err := w.StartedConfig(ctx, "acme", "builder-2"); err != nil || got.Key != second.Key || got.Flags != nil {
		t.Errorf("after a second start: %+v %v, want %s with no flags", got, err, second.Key)
	}
	was := first
	was.Started, was.Flags = false, nil
	if got, err := w.Config(ctx, "acme", "builder-2", spec.ConfigEffective, first.Key); err != nil || !reflect.DeepEqual(got, was) {
		t.Errorf("the first config, kept beside the second: %+v %v, want %+v", got, err, was)
	}
	version := spec.ConfigRow{Project: "acme", Agent: "builder-2", Kind: spec.ConfigVersion, Key: "ccccccccccccccc3",
		Body: json.RawMessage(`{"schema":2,"id":"ccccccccccccccc3"}`), At: at}
	if err := w.PutConfig(ctx, version); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Config(ctx, "acme", "builder-2", spec.ConfigVersion, version.Key); err != nil || !reflect.DeepEqual(got, version) {
		t.Errorf("the version reads %+v %v, want %+v", got, err, version)
	}
	if got, _ := w.StartedConfig(ctx, "acme", "builder-2"); got.Key != second.Key {
		t.Errorf("a kept version moved the started config to %s", got.Key)
	}
	if _, err := w.StartedConfig(ctx, "acme", "hub"); !errors.Is(err, spec.ErrNoConfig) {
		t.Errorf("hub, never started: %v, want ErrNoConfig", err)
	}
	if _, err := w.Config(ctx, "acme", "builder-2", spec.ConfigEffective, "ffffffffffff"); !errors.Is(err, spec.ErrNoConfig) {
		t.Errorf("a config never kept: %v, want ErrNoConfig", err)
	}
	for name, c := range map[string]spec.ConfigRow{
		"no body":           {Project: "acme", Agent: "hub", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaa1", At: at},
		"no kind":           {Project: "acme", Agent: "hub", Key: "aaaaaaaaaaa1", Body: json.RawMessage(`{}`), At: at},
		"a started version": {Project: "acme", Agent: "hub", Kind: spec.ConfigVersion, Key: "ccccccccccccccc3", Body: json.RawMessage(`{}`), At: at, Started: true},
		"a flag's value":    {Project: "acme", Agent: "hub", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaa1", Body: json.RawMessage(`{}`), At: at, Started: true, Flags: []string{"--model opus"}},
	} {
		if err := w.PutConfig(ctx, c); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}

	if err := w.MoveConfigs(ctx, "acme", "builder-2", "builder-3"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.StartedConfig(ctx, "acme", "builder-3"); err != nil || got.Key != second.Key || got.Agent != "builder-3" {
		t.Errorf("the moved start reads %+v %v", got, err)
	}
	if _, err := w.Config(ctx, "acme", "builder-3", spec.ConfigVersion, version.Key); err != nil {
		t.Errorf("the version did not move: %v", err)
	}
	if _, err := w.StartedConfig(ctx, "acme", "builder-2"); !errors.Is(err, spec.ErrNoConfig) {
		t.Errorf("the old name is still started: %v", err)
	}
	if err := w.MoveConfigs(ctx, "acme", "nobody", "builder-9"); err != nil {
		t.Errorf("moving a name with no configs: %v, want nothing to do", err)
	}
	if err := w.PutConfig(ctx, spec.ConfigRow{Project: "acme", Agent: "hub", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaa1", Body: json.RawMessage(`{}`), At: at, Started: true}); err != nil {
		t.Fatal(err)
	}
	if err := w.MoveConfigs(ctx, "acme", "builder-3", "hub"); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a move onto a started name: %v, want refused", err)
	}
	if got, err := w.StartedConfig(ctx, "acme", "builder-3"); err != nil || got.Key != second.Key {
		t.Errorf("a refused move moved %+v %v", got, err)
	}
}

// The configs a fleet's agents were last started with are one list, each the
// row StartedConfig gives its agent, by agent; a start whose config is not
// kept is a row with no time, not one left out, and another fleet's are none
// of them.
//
// What it costs when this fails: the plan reads no drift, or an agent's
// missing config as an agent never started.
func TestAFleetsStartedConfigsAreEachAgentsOwn(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	for i, c := range []spec.ConfigRow{
		{Agent: "hub", Key: "aaaaaaaaaaa1", Flags: []string{"--model"}, Started: true},
		{Agent: "builder-2", Key: "bbbbbbbbbbb2", Started: true},
		{Agent: "builder-2", Key: "ccccccccccc3", Started: true},
		{Agent: "builder-2", Key: "ddddddddddd4"},
		{Agent: "gone", Key: "eeeeeeeeeee5", Started: true},
	} {
		c.Project, c.Kind, c.Body, c.At = "acme", spec.ConfigEffective, json.RawMessage(`{"schema":1}`), at.Add(time.Duration(i)*time.Minute)
		if err := w.PutConfig(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.s.db.ExecContext(ctx, `DELETE FROM agent_configs WHERE agent = 'gone'`); err != nil {
		t.Fatal(err)
	}
	all, err := w.StartedConfigs(ctx, "acme")
	if err != nil || len(all) != 3 || all[0].Agent != "builder-2" || all[1].Agent != "gone" || all[2].Agent != "hub" {
		t.Fatalf("the started configs: %+v %v, want builder-2's, gone's and hub's", all, err)
	}
	if !all[1].At.IsZero() {
		t.Errorf("gone's config, not kept, reads %+v, want no time", all[1])
	}
	for _, got := range []spec.ConfigRow{all[0], all[2]} {
		if want, err := w.StartedConfig(ctx, "acme", got.Agent); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s's in the list %+v, alone %+v %v", got.Agent, got, want, err)
		}
	}
	if other, err := w.StartedConfigs(ctx, "tidy"); err != nil || len(other) != 0 {
		t.Errorf("tidy's: %+v %v, want none", other, err)
	}
}
