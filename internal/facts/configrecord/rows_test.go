package configrecord

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// started is a start of builder-2 on a config of hash, with flags.
func started(hash string, flags ...string) Start {
	return Start{Project: "acme", Agent: "builder-2", Hash: hash, Body: []byte(`{"hash":"` + hash + `"}`), Flags: flags}
}

// A start keeps the hash it started with, its config byte for byte and the
// flags the runtime passed, names alone: Started reads them back, and a word
// that is not a flag's name is refused before anything is kept (G-052, R6).
//
// What it costs when this fails: a value, a session id or a path, is kept
// in skein's state beside the config; or an agent started with flags
// reads as never started.
func TestAStartKeepsTheFlagNames(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)} // the configs are held in memory by state folder: a folder of this run's own
	const hash = "0123456789ab"
	for _, bad := range []string{"opus", "--model opus", "--settings=/state/settings.json", "8f14e45f-ceea-467a-9a36-dedd4bea2543", ""} {
		if err := Record(t.Context(), d, started(hash, "--session-id", bad)); err == nil {
			t.Errorf("%q was taken as a flag's name", bad)
		}
	}
	if _, _, err := Started(t.Context(), d, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("a refused record kept a start: %v", err)
	}
	if err := Record(t.Context(), d, started(hash, "--session-id", "--model", "--autocompact", "--remote-control")); err != nil {
		t.Fatal(err)
	}
	row, err := configs.Of(d.State).StartedConfig(t.Context(), "acme", "builder-2")
	if want := []string{"--session-id", "--model", "--autocompact", "--remote-control"}; err != nil || row.Key != hash || row.Kind != spec.ConfigEffective || !slices.Equal(row.Flags, want) {
		t.Errorf("the start kept %s %s %q %v, want %s %q", row.Kind, row.Key, row.Flags, err, hash, want)
	}
	if got, b, err := Started(t.Context(), d, "acme", "builder-2"); err != nil || got != hash || string(b) != `{"hash":"0123456789ab"}` {
		t.Errorf("read back: %s %s %v", got, b, err)
	}
	if err := Record(t.Context(), d, started(hash)); err != nil {
		t.Fatal(err)
	}
	if row, _ := configs.Of(d.State).StartedConfig(t.Context(), "acme", "builder-2"); row.Flags != nil {
		t.Errorf("no flags: %q", row.Flags)
	}
}

// An older start's config is still read by its hash after the next start, a
// hash that is not 12 hex is refused as no hash, and an instance with no
// name of its own keeps nothing.
//
// What it costs when this fails: a report can't say what changed between two
// starts, or a path typed for a hash reaches the store.
func TestAStoredConfigIsReadByItsHashAlone(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	for _, hash := range []string{"aaaaaaaaaaa1", "aaaaaaaaaaa2"} {
		if err := Record(t.Context(), d, started(hash)); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := Stored(t.Context(), d, "acme", "builder-2", "aaaaaaaaaaa1"); err != nil || string(b) != `{"hash":"aaaaaaaaaaa1"}` {
		t.Errorf("the first start's config: %s %v", b, err)
	}
	if _, err := Stored(t.Context(), d, "acme", "builder-2", "aaaaaaaaaaa3"); !errors.Is(err, spec.ErrNoConfig) {
		t.Errorf("a hash nothing kept: %v, want %v", err, spec.ErrNoConfig)
	}
	for _, bad := range []string{"../../x", "", "aaaaaaaaaaa", "aaaaaaaaaaa12", "AAAAAAAAAAA1"} {
		if _, err := Stored(t.Context(), d, "acme", "builder-2", bad); err == nil || errors.Is(err, spec.ErrNoConfig) {
			t.Errorf("%q was looked up as a hash: %v", bad, err)
		}
	}
	nameless := started("aaaaaaaaaaa1")
	nameless.Agent = ""
	if err := Record(t.Context(), d, nameless); err == nil {
		t.Error("an instance's config was recorded with no name")
	}
}

// With the Engine down a start's config is unread, never "not started"
// nor the same as now (R5), and where no Engine ever ran nothing was
// started, so there is nothing to compare.
//
// What it costs when this fails: the plan reads an agent whose config it
// could not read as never started, and shows no drift for a key that
// changed.
func TestAConfigTheEngineCannotAnswerForIsUnread(t *testing.T) {
	t.Parallel()
	down, never := paths.Dirs{State: isolate.TempDir(t)}, paths.Dirs{State: isolate.TempDir(t)} // this run's own, as above
	configs.Of(down.State).Break(spec.ErrEngineDown)
	configs.Of(never.State).Break(spec.ErrEngineNeverRan)
	if _, _, err := Started(t.Context(), down, "acme", "builder-2"); err == nil || errors.Is(err, ErrNotStarted) {
		t.Errorf("the Engine down: %v, want unread", err)
	}
	if _, _, err := Started(t.Context(), never, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Errorf("no Engine ever ran: %v, want ErrNotStarted", err)
	}
}
