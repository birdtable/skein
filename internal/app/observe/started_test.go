package observe

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: the reconcile compares a live session
// with the config the roster says now, so a key changed since the start
// reads as applied, or a session whose stored config is gone reads as
// matching, with nothing said.
func TestStartedConfig(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	const started, now, gone = "0123456789abcdef", "fedcba9876543210", "00000000000000aa"
	for id, model := range map[string]string{started: "sonnet", now: "opus"} {
		err := configrecord.Keep(dir, configrecord.Config{
			ID: id, RosterCommit: configrecord.Unread,
			Parts:     []configrecord.Part{{Kind: "config", Name: "model", Digest: id}},
			Effective: json.RawMessage(`{"model":"` + model + `"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(_, id string) (configrecord.Config, error) { return configrecord.Stored(dir, id) }

	bound := map[string]*spec.Binding{
		"builder":   {Config: started},
		"builder-2": {Config: gone},
		"builder-3": {Config: "0123456789ab"},
		"builder-4": {},
	}
	unbound := map[string]error{"builder-5": errors.New("permission denied")}
	live := []string{"builder", "builder-2", "builder-3", "builder-4", "builder-5", "builder-6"}
	got := Started(live, bound, unbound, read)

	// The model changed in the roster since the start: the started config
	// is the one the binding names, not the roster's now.
	s := got["builder"]
	var eff struct{ Model string }
	if err := json.Unmarshal(s.Config.Effective, &eff); err != nil || s.ID != started || s.Unread != "" || eff.Model != "sonnet" {
		t.Errorf("builder started with %+v (model %q, %v), want %s holding sonnet, read", s, eff.Model, err, started)
	}

	for agent, want := range map[string]string{
		"builder-2": "not stored",
		"builder-3": "not a configuration version",
		"builder-4": "passed no SKEIN_CONFIG",
		"builder-5": "permission denied",
		"builder-6": "no binding",
	} {
		if s := got[agent]; !strings.Contains(s.Unread, want) || s.Config.ID != "" {
			t.Errorf("%s: %+v, want unread, saying %q", agent, s, want)
		}
	}
	if s := Started([]string{"builder"}, bound, nil, nil)["builder"]; s.Unread == "" || s.ID != started {
		t.Errorf("no reader: %+v, want unread with the binding's id", s)
	}
	if len(got) != len(live) {
		t.Errorf("%d agents answered, want one for each of %d live", len(got), len(live))
	}
}
