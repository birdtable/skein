package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// counted is a runtime whose Detect reports version and counts its calls.
type counted struct {
	probed
	calls *atomic.Int32
}

func (c counted) Detect(ctx context.Context) (spec.Info, error) {
	c.calls.Add(1)
	return c.probed.Detect(ctx)
}

// wired is the build's runtimes, each name making rt.
type wired struct{ rt spec.Runtime }

func (w wired) Runtime(string) spec.RuntimeCaps { return spec.RuntimeCaps{Maker: maker(w)} }

type maker struct{ rt spec.Runtime }

func (m maker) Make(spec.Liveness, []spec.Home, spec.Git) spec.Runtime { return m.rt }

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// started is a start's effective config: two instruction files, the
// agent's unread, and the values a start records.
func started(agent string) config.Effective {
	return config.Effective{
		Project: "acme", Agent: agent, Kind: "builder", Runtime: "claude", Model: "opus", Mode: "acceptEdits",
		Allow: []string{"Bash(go test:*)"}, Priority: 2,
		Instructions: []config.Instruction{
			{Level: "kind", Path: "kinds/builder.md", Digest: digestOf("card\n"), Bytes: 5},
			{Level: "agent", Path: "agents/" + agent + ".md"},
		},
		Limits:  config.Limits{Cap: 4},
		Hash:    "0123456789ab",
		Sources: map[string][]config.Source{"model": {{Level: "kind", File: "kinds/builder.toml", Line: 1}}},
		Notes:   []string{"context held under its ceiling"},
		Unread:  []string{"agents/" + agent + ".md"},
	}
}

var hex16 = regexp.MustCompile(`^[0-9a-f]{16}$`)

// A start's recorder writes the 12-hex record and `started` byte for byte as
// config.Record does, and beside them config/<id>.json: the 16-hex id of the
// Inputs it built, schema 2, its parts and the effective config, which
// configrecord.Stored reads back. The runtime is probed once for the run.
//
// What it costs when this fails: no start keeps a configuration version, so
// nothing can say what an agent ran under by its id, or a start's record
// moves and every agent reads as drifted.
func TestAStartKeepsItsConfigVersion(t *testing.T) {
	t.Parallel()
	e := started("builder-2")
	var calls atomic.Int32
	rec := NewRecorder(wired{counted{probed{version: "2.1.330"}, &calls}})
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := rec.Record(d, e, "--model"); err != nil {
		t.Fatalf("Record: %v", err)
	}
	dir, err := config.Dir(d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}

	plain := paths.Dirs{State: isolate.TempDir(t)}
	if err := config.Record(plain, e, "--model"); err != nil {
		t.Fatal(err)
	}
	plainDir, _ := config.Dir(plain, "acme", "builder-2")
	for _, name := range []string{"started", e.Hash + ".json"} {
		got, gerr := os.ReadFile(filepath.Join(dir, name))
		want, werr := os.ReadFile(filepath.Join(plainDir, name))
		if gerr != nil || werr != nil || string(got) != string(want) {
			t.Errorf("%s: %q (%v), config.Record writes %q (%v)", name, got, gerr, want, werr)
		}
	}

	in, err := VersionInputs(e, roster.Runtime{Name: "claude", Version: "2.1.330"})
	if err != nil {
		t.Fatal(err)
	}
	id := roster.VersionID(in)
	if !hex16.MatchString(id) {
		t.Fatalf("the id %q is not 16 hex", id)
	}
	files, _ := os.ReadDir(dir)
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	if want := []string{e.Hash + ".json", id + ".json", "started"}; !slices.Equal(sorted(names), sorted(want)) {
		t.Fatalf("config/ holds %q, want %q", names, want)
	}

	c, err := configrecord.Stored(dir, id)
	if err != nil {
		t.Fatalf("Stored(%s): %v", id, err)
	}
	if c.Schema != configrecord.Schema2 || c.ID != id || len(c.Parts) != len(roster.Parts(in)) {
		t.Errorf("kept: schema %d, id %s, %d parts; want schema 2, %s, %d", c.Schema, c.ID, len(c.Parts), id, len(roster.Parts(in)))
	}
	var eff config.Effective
	if err := json.Unmarshal(c.Effective, &eff); err != nil || eff.Agent != "builder-2" || eff.Hash != e.Hash {
		t.Errorf("its effective config: agent %q hash %q (%v)", eff.Agent, eff.Hash, err)
	}
	var unread, runtime bool
	for _, p := range c.Parts {
		switch {
		case p.Kind == "instruction" && p.Level == "agent":
			unread = p.Digest == "" // R5: unread, never an empty file's digest
		case p.Kind == "runtime":
			runtime = p.Name == "claude" && p.ValueDigest == digestOf("2.1.330")
		}
	}
	if !unread || !runtime {
		t.Errorf("parts %+v: the unread file keeps \"\" %v, the runtime is claude 2.1.330 %v", c.Parts, unread, runtime)
	}

	if err := rec.Record(d, started("builder-3")); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("the runtime was probed %d times in one run, want once", n)
	}
}

// A runtime whose version cannot be read still keeps a version, with the
// runtime unread (R5), and a record that cannot be written refuses before
// any version is kept.
func TestAStartKeepsItsVersionWithTheRuntimeUnread(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	rec := NewRecorder(wired{probed{err: errors.New("exit 1")}})
	e := started("builder-2")
	if err := rec.Record(d, e); err != nil {
		t.Fatalf("Record: %v", err)
	}
	dir, _ := config.Dir(d, "acme", "builder-2")
	in, _ := VersionInputs(e, roster.Runtime{Name: "claude", Version: Unread})
	if _, err := configrecord.Stored(dir, roster.VersionID(in)); err != nil {
		t.Errorf("the version with the runtime unread: %v", err)
	}

	instance := started("")
	if err := rec.Record(paths.Dirs{State: isolate.TempDir(t)}, instance); err == nil {
		t.Error("an instance with no name of its own was recorded")
	}
}

// Two starts whose instruction files differ only in their paths keep one
// id; one file's contents changed keeps another. An unread file is never
// the same part as one read empty.
//
// What it costs when this fails: moving a card to another level, or reading
// the roster on another machine, reads as a new configuration, or a changed
// card reads as the same one.
func TestTheKeptIDMovesWithContentNotPath(t *testing.T) {
	t.Parallel()
	rt := roster.Runtime{Name: "claude", Version: "2.1.330"}
	keep := func(e config.Effective) string {
		t.Helper()
		dir := isolate.TempDir(t)
		if err := KeepVersion(dir, e, rt, configrecord.Unread); err != nil {
			t.Fatalf("KeepVersion: %v", err)
		}
		files, _ := os.ReadDir(dir)
		if len(files) != 1 {
			t.Fatalf("kept %d files, want 1", len(files))
		}
		return files[0].Name()
	}

	base := started("builder-2")
	moved := started("builder-2")
	moved.Instructions[0].Path = "elsewhere/kinds/builder.md"
	moved.Sources = map[string][]config.Source{"model": {{Level: "kind", File: "elsewhere/kinds/builder.toml", Line: 7}}}
	if a, b := keep(base), keep(moved); a != b {
		t.Errorf("the same files at other paths: %s and %s, want one id", a, b)
	}

	changed := started("builder-2")
	changed.Instructions[0].Digest = digestOf("card, changed\n")
	if a, b := keep(base), keep(changed); a == b {
		t.Errorf("a changed card kept the id %s", a)
	}

	empty := started("builder-2")
	empty.Instructions[1].Digest = digestOf("")
	if a, b := keep(base), keep(empty); a == b {
		t.Errorf("an unread file and one read empty kept one id %s", a)
	}
}

// The config part is the effective values without the instructions, the
// hash, the sources, the notes and the unread files.
func TestTheConfigPartIsTheValuesAlone(t *testing.T) {
	t.Parallel()
	in, err := VersionInputs(started("builder-2"), roster.Runtime{Name: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"instructions", "hash", "sources", "notes", "unread"} {
		if _, ok := in.Config[k]; ok {
			t.Errorf("the config part holds %s", k)
		}
	}
	for _, k := range []string{"agent", "model", "permissionMode", "allow", "limits", "priority"} {
		if _, ok := in.Config[k]; !ok {
			t.Errorf("the config part lacks %s", k)
		}
	}
	if in.Model != "opus" || len(in.Instructions) != 2 || in.Instructions[1].Digest != "" {
		t.Errorf("inputs: model %q, instructions %+v", in.Model, in.Instructions)
	}
}

// Caps is what the claude stand-in holds: a hook-bound guard among them.
func (probed) Caps() spec.CapabilitySet {
	return spec.CapabilitySet{spec.CapStatus: true, spec.CapGuardClosed: true}
}

// statusOnly is a runtime that holds status alone, as the recorded runtime
// does: no capability of it runs through a hook.
type statusOnly struct{ probed }

func (statusOnly) Name() string { return "recorded" }

func (statusOnly) Caps() spec.CapabilitySet { return spec.CapabilitySet{spec.CapStatus: true} }

// A recorder over a runtime whose Caps hold no hook-bound capability keeps
// a version whose hooks part is the one empty part, though the inputs it is
// handed carry a hook (ruling 10); over a runtime with hooks it keeps the
// hook. Until #1861 gives the hooks part a source the inputs carry none, so
// the test hands the recorder one.
//
// What it costs when this fails: a recorded-only run's version names a
// guard that never ran, and its record says the run was held by it.
func TestRecordedRunKeepsHooksNone(t *testing.T) {
	t.Parallel()
	hook := []byte(`[{"name":"PreToolUse","digest":"d1","mode":"block"}]`)
	keep := func(t *testing.T, rt spec.Runtime) []configrecord.Part {
		t.Helper()
		rec := NewRecorder(wired{rt})
		var in roster.Inputs
		rec.inputs = func(e config.Effective, part roster.Runtime) (roster.Inputs, error) {
			var err error
			in, err = VersionInputs(e, part)
			if err != nil {
				return in, err
			}
			// roster names no Hook outside its version package; its JSON does.
			return in, json.Unmarshal(hook, &in.Hooks)
		}
		d := paths.Dirs{State: isolate.TempDir(t)}
		if err := rec.Record(d, started("builder-2")); err != nil {
			t.Fatalf("Record: %v", err)
		}
		if len(in.Hooks) != 1 {
			t.Fatalf("the inputs handed in carry %d hooks, want 1", len(in.Hooks))
		}
		dir, _ := config.Dir(d, "acme", "builder-2")
		var kept []configrecord.Part
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			id := strings.TrimSuffix(f.Name(), ".json")
			if !hex16.MatchString(id) {
				continue
			}
			c, err := configrecord.Stored(dir, id)
			if err != nil {
				t.Fatalf("Stored(%s): %v", id, err)
			}
			for _, p := range c.Parts {
				if p.Kind == "hook" {
					kept = append(kept, p)
				}
			}
		}
		return kept
	}

	t.Run("no hooks", func(t *testing.T) {
		t.Parallel()
		if got := keep(t, statusOnly{probed{version: "1"}}); len(got) != 1 || got[0] != (configrecord.Part{Kind: "hook"}) {
			t.Errorf("a runtime with no hooks kept the hooks part %+v, want the one empty part (none)", got)
		}
	})
	t.Run("hooks", func(t *testing.T) {
		t.Parallel()
		if got := keep(t, probed{version: "2.1.330"}); len(got) != 1 || got[0].Name != "PreToolUse" || got[0].Mode != "block" {
			t.Errorf("a runtime with hooks kept the hooks part %+v, want PreToolUse", got)
		}
	})
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}
