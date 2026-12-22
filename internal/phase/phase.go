// Package phase reads which phase holds a project: the phase file on the default branch of the repo
// [phase] names, through a cache in skein's state folder, and what
// skein.toml's [states.<name>] says that phase allows. A file that can't be
// fetched, isn't JSON, lacks phase or decision, or names a phase with no
// table is unread, and every caller that guards treats unread as no.
package phase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

// File is the phase file: which phase holds, since when, and the decision
// that put it there. Other keys are the project's and are ignored.
type File struct {
	Phase    string `json:"phase"`
	Since    string `json:"since,omitempty"`
	Decision string `json:"decision"`
	Why      string `json:"why,omitempty"`
	Rule     string `json:"rule,omitempty"`
}

// MaxFile is the most of a phase file read: a few lines.
const MaxFile = 64 << 10

// Parse is a phase file's bytes, checked against its rules.
func Parse(b []byte) (File, error) {
	if len(b) > MaxFile {
		return File{}, fmt.Errorf("the phase file is %d bytes, more than the %d skein reads", len(b), MaxFile)
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return File{}, fmt.Errorf("the phase file is not JSON: %w", err)
	}
	f.Phase, f.Decision = strings.TrimSpace(f.Phase), strings.TrimSpace(f.Decision)
	switch {
	case f.Phase == "":
		return File{}, errors.New("the phase file has no phase")
	case f.Decision == "":
		return File{}, errors.New("the phase file has no decision")
	}
	return f, nil
}

// A Source is where the phase file is read from. fetch is whether it may
// go to the network first, within gitread.FetchTimeout.
type Source interface {
	Read(ctx context.Context, fetch bool) ([]byte, error)
}

// Git is the phase file on the remote default branch of a main clone.
type Git struct{ Clone, File string }

// Read fetches when asked, then reads the file at origin/HEAD. A failed
// fetch is the reading's error: an old ref is not today's phase.
func (g Git) Read(ctx context.Context, fetch bool) ([]byte, error) {
	if fetch {
		if err := gitread.Fetch(ctx, g.Clone); err != nil {
			return nil, err
		}
	}
	return gitread.Show(ctx, g.Clone, gitread.DefaultRef, g.File)
}

// SourceOf is the Git source for f's [phase], its clone placed by d, nil
// when there is none.
func SourceOf(d paths.Dirs, f *formation.Formation) (Source, error) { //nolint:iface // port: the Source a phase is read through, as on main (the line only hands it the Dirs)
	if f.Phase == nil {
		return nil, nil
	}
	clone, err := f.CloneDir(d, f.Phase.Repo)
	if err != nil {
		return nil, err
	}
	return Git{Clone: clone, File: f.Phase.File}, nil
}

// Fake is a Source a test fills: Body, or Err, and how often it was asked.
type Fake struct {
	Body    []byte
	Err     error
	Calls   int
	Fetched int
}

// Read is Body or Err.
func (f *Fake) Read(_ context.Context, fetch bool) ([]byte, error) {
	f.Calls++
	if fetch {
		f.Fetched++
	}
	return f.Body, f.Err
}

// A Reading is the phase as one caller read it.
type Reading struct {
	// Configured is false for a project with no [phase]: always building,
	// the only default.
	Configured bool
	File       File
	// Rules is what skein.toml says the phase allows.
	Rules formation.PhaseRules
	// At is when the file was read from the remote.
	At time.Time
	// Stale is a reading off the clone's last fetch, the brief's fallback
	// when a fetch fails. A guard never takes one.
	Stale bool
	// Cached is a reading from cache/phase.json, read from the remote at At
	// and younger than max_age, not from the source on this call: what holds
	// a start then says so, with its age, since the remote may have moved
	// since.
	Cached bool
	// Err is why the phase is unread. A guard denies on it.
	Err error
}

// Known is a reading that holds a phase and its rules.
func (r Reading) Known() bool { return r.Err == nil }

// Unattended is a configured phase that runs with nobody watching.
func (r Reading) Unattended() bool { return r.Configured && r.Err == nil && r.Rules.Unattended }

// MayAsk is whether agent, of kind, may ask a person in this phase: any
// agent when the phase is attended or there is none, and in an unattended
// phase only one its ask names, by name or by kind.
func (r Reading) MayAsk(agent, kind string) bool {
	if !r.Unattended() {
		return true
	}
	return formation.Allows(r.Rules.Ask, agent) || (kind != "" && formation.Allows(r.Rules.Ask, kind))
}

// RepoAllowed is whether the phase lets a gated command reach repo.
func (r Reading) RepoAllowed(repo string) bool {
	return !r.Configured || (r.Err == nil && formation.Allows(r.Rules.Repos, repo))
}

// cached is cache/phase.json: what was read, and when.
type cached struct {
	At   time.Time       `json:"at"`
	Body json.RawMessage `json:"body"`
}

// CachePath is <state>/<project>/cache/phase.json, in d's state folder.
func CachePath(d paths.Dirs, project string) (string, error) {
	b, err := d.Agent(project, "x")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(b)), "cache", "phase.json"), nil
}

// Options are how one caller reads: whether it may fetch, and whether it
// takes a stale read when the fetch fails (the brief does; a guard never).
type Options struct {
	Fetch     bool
	TakeStale bool
	// Fresh reads the source first, whatever the cache's age, and falls back
	// to a cache younger than max_age only when the source can't be read: a
	// command a person runs (plan, up) reads the phase as it is now, not as a
	// round before them cached it.
	Fresh bool
	Now   func() time.Time
	// Dirs is skein's folders: the cache in its state folder.
	Dirs paths.Dirs
}

// Read is f's phase now: the cache while it is younger than max_age, else
// the source, whose fresh read is cached. With o.Fresh the source comes first.
func Read(ctx context.Context, f *formation.Formation, src Source, o Options) Reading {
	if f.Phase == nil {
		return Reading{}
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	r := Reading{Configured: true}
	path, err := CachePath(o.Dirs, f.Project)
	if err != nil {
		r.Err = err
		return r
	}
	c, ok := readCache(path)
	young := ok && now().Sub(c.At) < f.Phase.Age() && now().Sub(c.At) >= 0
	if young && (!o.Fresh || !o.Fetch || src == nil) {
		r = r.rules(f, c.Body, c.At)
		r.Cached = true
		return r
	}
	if src == nil {
		r.Err = errors.New("no source for the phase file")
		return r
	}
	b, err := src.Read(ctx, o.Fetch)
	if err == nil && o.Fetch {
		r = r.rules(f, b, now())
		if r.Err == nil {
			_ = step.Act(ctx, func(context.Context) error { return writeCache(path, cached{At: r.At, Body: b}) }) //nolint:errcheck // a cache: the next read fetches again
		}
		return r
	}
	if young {
		r = r.rules(f, c.Body, c.At)
		r.Cached = true
		return r
	}
	if o.TakeStale {
		if err != nil {
			b, err = src.Read(ctx, false)
		}
		if err == nil {
			r = r.rules(f, b, time.Time{})
			r.Stale = true
			return r
		}
	}
	if err == nil {
		err = fmt.Errorf("the cached phase is older than max_age %s, and this reader may not fetch", f.Phase.Age())
	}
	r.Err = fmt.Errorf("%s in %s: %w", f.Phase.File, f.Phase.Repo, err)
	return r
}

func (r Reading) rules(f *formation.Formation, b []byte, at time.Time) Reading {
	file, err := Parse(b)
	if err != nil {
		r.Err = fmt.Errorf("%s in %s: %w", f.Phase.File, f.Phase.Repo, err)
		return r
	}
	rules, ok := f.Phases[file.Phase]
	if !ok {
		r.Err = fmt.Errorf("the phase is %q, and skein.toml has no [states.%s] saying what it allows", file.Phase, file.Phase)
		return r
	}
	r.File, r.Rules, r.At = file, rules, at
	return r
}

// caches keeps each phase cache file as it was read, by path, until the
// file's stat moves (the same rule as the config's): a hook's answer
// reads it on every tool call, and a write of it (writeCache) moves it.
var caches fingerprint.Kept[string, cached] //nolint:gochecknoglobals // one cache for the process, safe for several goroutines

// errNoCache is a cache file that is missing or holds no read.
var errNoCache = errors.New("no phase cache")

func readCache(path string) (cached, bool) {
	c, err := caches.Get(path, func(began time.Time) (cached, fingerprint.Print, error) {
		take := func() fingerprint.Print { return fingerprint.Take(os.Stat, began, []string{path}) }
		b, err := os.ReadFile(path) //nolint:gosec // skein's own state folder
		if err != nil {
			return cached{}, take(), errNoCache
		}
		var c cached
		if json.Unmarshal(b, &c) != nil || c.At.IsZero() {
			return cached{}, take(), errNoCache
		}
		return c, take(), nil
	})
	return c, err == nil
}

func writeCache(path string, c cached) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return write.File(path, append(b, '\n'), write.Mode(0o600))
}

// Line is the phase as the brief and status say it: "paused, since
// 2026-10-21 (the decision): why", and what it allows.
func (r Reading) Line() string {
	switch {
	case !r.Configured:
		return ""
	case r.Err != nil:
		return "unread: " + r.Err.Error()
	}
	s := r.File.Phase
	if r.File.Since != "" {
		s += ", since " + r.File.Since
	}
	s += " (" + r.File.Decision + ")"
	if w := first(r.File.Why, r.File.Rule); w != "" {
		s += ": " + w
	}
	if r.Stale {
		s += " [as of the last fetch: the remote could not be read]"
	}
	return s
}

// Allows is what the phase lets happen, in a line.
func (r Reading) Allows() string {
	if !r.Configured || r.Err != nil {
		return ""
	}
	list := func(l []string, none string) string {
		if len(l) == 0 {
			return none
		}
		if formation.Allows(l, "") {
			return "any"
		}
		return strings.Join(l, ", ")
	}
	s := "starts " + list(r.Rules.Roles, "nothing") + "; pushes to " + list(r.Rules.Repos, "no repo")
	if r.Rules.Unattended {
		s += "; unattended: questions go to your lead, not a person"
	}
	return s
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
