package lifecycle

// A start keeps its configuration version: schema 2, the 16-hex id
// over the version's parts, a row beside the 12-hex config config.Record
// keeps. The 12-hex record, `started` and SKEIN_CONFIG stay
// as they were (R1: what is applied is what was shown), so nothing reads as
// drifted; SKEIN_CONFIG does not move to the id here. A runtime whose
// Caps hold no hooks keeps the hooks part none (ruling 10), so the
// record never implies a guard that did not run.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// probeWait bounds the runtime's version probe: a start waits no longer
// than this for `--version`, and a probe past it reads as Unread (R5).
const probeWait = 5 * time.Second

// recordWait bounds a start's keeping of its config and its version: two
// rows through the Engine's socket, each a write, so each may take
// spec.EngineWriteWait.
const recordWait = 2 * spec.EngineWriteWait

// WrapProbe is what the version probe calls its runtime through:
// cmd/skein's wiring records the probe's detect as an edge, so every
// `--version` a run makes is in the record. nil calls the runtime as made.
var WrapProbe func(spec.Runtime) spec.Runtime //nolint:gochecknoglobals // the build's one wiring seam, as spec.Wired; cmd/skein's init fills it

// Runtimes are the build's runtimes by name, as spec.Wired holds them: ""
// is the one registered.
type Runtimes interface {
	Runtime(name string) spec.RuntimeCaps
}

// A Recorder is a fleet's Record for Apply: config.Record as it was, then
// the configuration version. Each runtime's version and Caps are read once,
// at the first start that names it, and kept for the rest of the run.
// Apply's starts run one after another, so a Recorder holds no lock and is
// not for two goroutines at once.
type Recorder struct {
	runtimes Runtimes
	wrap     func(spec.Runtime) spec.Runtime
	probed   map[string]probe
	// inputs builds a start's version inputs: VersionInputs, which a test
	// swaps to hand the recorder hooks before the hooks part has a source.
	inputs func(config.Effective, roster.Runtime) (roster.Inputs, error)
	// git and roster read the roster's commit (WithRoster), and commit is
	// it once read, "" before.
	git    spec.Git
	roster string
	commit string
}

// probe is what a runtime's first start read of it: its part of the
// version and its Caps.
type probe struct {
	part roster.Runtime
	caps spec.CapabilitySet
}

// NewRecorder is a Recorder over rs, one per run.
func NewRecorder(rs Runtimes) *Recorder {
	return &Recorder{runtimes: rs, wrap: WrapProbe, probed: map[string]probe{}, inputs: VersionInputs}
}

// Record keeps e by config.Record, unchanged, and then its configuration
// version beside it. A version that cannot be kept refuses the start as a
// config that cannot be kept does.
func (r *Recorder) Record(d paths.Dirs, e config.Effective, flags ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), recordWait) //nolint:forbidigo // go.concurrency.1: bounded by recordWait; Apply's Record seam hands in no context
	defer cancel()
	if err := config.Record(ctx, d, e, flags...); err != nil {
		return err
	}
	p := r.runtime(e.Runtime)
	in, err := r.inputs(e, p.part)
	if err != nil {
		return fmt.Errorf("keeping its configuration version: %w", err)
	}
	if err := keep(ctx, d, e, roster.ForCaps(in, p.caps), r.rosterCommit()); err != nil {
		return fmt.Errorf("keeping its configuration version: %w", err)
	}
	return nil
}

// runtime is the runtime called name as its first ask read it: its version
// probed under probeWait, and its Caps.
func (r *Recorder) runtime(name string) probe {
	if p, ok := r.probed[name]; ok {
		return p
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeWait) //nolint:forbidigo // go.concurrency.1: bounded by probeWait; Apply's Record seam hands in no context
	defer cancel()
	rt := r.runtimes.Runtime(name).Maker.Make(nil, nil, nil)
	if r.wrap != nil {
		rt = r.wrap(rt)
	}
	p := probe{part: RuntimeVersion(ctx, rt), caps: rt.Caps()}
	r.probed[name] = p
	return p
}

// KeepVersion keeps e's configuration version for its agent under d, with
// rt as its runtime part and commit as its roster's commit, and answers
// nothing else: the id is the version package's, over VersionInputs(e, rt),
// and the commit is beside it, never in it.
func KeepVersion(ctx context.Context, d paths.Dirs, e config.Effective, rt roster.Runtime, commit string) error {
	in, err := VersionInputs(e, rt)
	if err != nil {
		return err
	}
	return keep(ctx, d, e, in, commit)
}

// keep keeps the version of in, with e as its effective config and commit
// as its roster's commit, for e's agent under d.
func keep(ctx context.Context, d paths.Dirs, e config.Effective, in roster.Inputs, commit string) error {
	eff, err := json.Marshal(e)
	if err != nil {
		return err
	}
	vparts := roster.Parts(in)
	parts := make([]configrecord.Part, len(vparts))
	for i, p := range vparts {
		parts[i] = configrecord.Part{Kind: string(p.Kind), Name: p.Name, Digest: p.Digest, Level: p.Level, Mode: p.Mode, ValueDigest: p.ValueDigest}
	}
	c := configrecord.Config{ID: roster.VersionID(in), RosterCommit: commit, Parts: parts, Effective: eff}
	b, err := configrecord.Encode(c)
	if err != nil {
		return err
	}
	return config.KeepVersion(ctx, d, e.Project, e.Agent, c.ID, b)
}

// notConfig are the Effective's keys that are not its config part: the
// instructions are parts of their own, by contents, so a path here would
// move the id when a file moves; the hash, sources, notes and unread files
// say where values came from and what a merge did, not what they are.
func notConfig() []string { return []string{"instructions", "hash", "sources", "notes", "unread"} }

// VersionInputs are e's configuration version's inputs: its values as the
// config part, each instruction file by level, path and digest (an unread
// file's digest "", never an empty file's, R5), the model, and rt. Hooks,
// rules, the template, skein's version and the machine's profile stay
// empty until their sources exist.
func VersionInputs(e config.Effective, rt roster.Runtime) (roster.Inputs, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return roster.Inputs{}, err
	}
	var values map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber() // a number keeps its text, so its digest is the config's own
	if err := dec.Decode(&values); err != nil {
		return roster.Inputs{}, err
	}
	for _, k := range notConfig() {
		delete(values, k)
	}
	ins := make([]roster.Instruction, len(e.Instructions))
	for i, x := range e.Instructions {
		ins[i] = roster.Instruction{Level: x.Level, Path: x.Path, Digest: x.Digest}
	}
	return roster.Inputs{Config: values, Instructions: ins, Runtime: rt, Model: e.Model}, nil
}
