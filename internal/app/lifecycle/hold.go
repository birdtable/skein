package lifecycle

// The phase file's push holds, as skein hold says them and the Engine's
// worker reads them. skein writes no phase file: a person or the hub adds a hold's entry
// to it and takes it out, so a new hold here is the entry to add, and a
// lift the one to remove.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/phase"
)

// holdSince is how a hold's start is written: the minute, in UTC.
const holdSince = "2006-01-02T15:04Z"

// ErrNoPhase is a roster with no [phase]: it has no phase file to hold a push in.
var ErrNoPhase = errors.New("skein.toml has no [phase], so there is no phase file to hold a push in")

// HoldsNow are f's push holds as the phase file holds them now, read from
// its source past the cache, and the reading, whose Err says why none could
// be read.
func HoldsNow(ctx context.Context, f *formation.Formation, dirs paths.Dirs, now time.Time, source func(paths.Dirs, *formation.Formation) (phase.Source, error)) ([]phase.Hold, phase.Reading, error) {
	if f.Phase == nil {
		return nil, phase.Reading{}, ErrNoPhase
	}
	src, err := source(dirs, f)
	if err != nil {
		return nil, phase.Reading{}, err
	}
	r := phase.Read(ctx, f, src, phase.Options{Fetch: true, Fresh: true, Now: func() time.Time { return now }, Dirs: dirs})
	if !r.Known() {
		return nil, r, r.Err
	}
	return r.File.Holds, r, nil
}

// LiveHolds is the ids of f's push holds in force, for a watch round, and
// false where the phase can't be read now: no hold is taken as lifted on a
// read that failed or is stale. A cache younger than max_age serves, as it
// does the gate, so a round wakes an agent no sooner than its push goes.
func LiveHolds(f *formation.Formation, dirs paths.Dirs, now time.Time, source func(paths.Dirs, *formation.Formation) (phase.Source, error)) func(context.Context) ([]string, bool) {
	return func(ctx context.Context) ([]string, bool) {
		if f.Phase == nil {
			return nil, true
		}
		src, err := source(dirs, f)
		if err != nil {
			return nil, false
		}
		ctx, cancel := context.WithTimeout(ctx, unattendedFetch)
		defer cancel()
		r := phase.Read(ctx, f, src, phase.Options{Fetch: true, Now: func() time.Time { return now }, Dirs: dirs})
		if !r.Known() || r.Stale {
			return nil, false
		}
		ids := make([]string, 0, len(r.File.Holds))
		for _, h := range r.File.Holds {
			ids = append(ids, h.ID)
		}
		return ids, true
	}
}

// A HoldAsk is a new hold as a person gives it: its scope (the project, or
// a repo as owner/name), a branch pattern or none, its owner, condition
// and reason.
type HoldAsk struct {
	Scope, Branch, Owner, Until, Reason string
}

// NewHold is the hold a asks for, begun at now: its id is the first six hex
// characters of a digest of what it holds, who and when, after an h.
func NewHold(f *formation.Formation, a HoldAsk, now time.Time) (phase.Hold, error) {
	given := a.Scope
	h := phase.Hold{Scope: strings.TrimSpace(a.Scope), Branch: strings.TrimSpace(a.Branch), Owner: strings.TrimSpace(a.Owner),
		Until: strings.TrimSpace(a.Until), Reason: strings.TrimSpace(a.Reason), Since: now.UTC().Format(holdSince)}
	if h.Scope != f.Project && strings.Count(h.Scope, "/") != 1 {
		return phase.Hold{}, fmt.Errorf("%q is no scope: give the project, %s, or a repo as owner/name", given, f.Project)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{h.Scope, h.Branch, h.Owner, h.Since}, "|")))
	h.ID = "h" + hex.EncodeToString(sum[:])[:6]
	if err := phase.CheckHold(h); err != nil {
		return phase.Hold{}, err
	}
	return h, nil
}

// HoldByID is the hold of holds named id.
func HoldByID(holds []phase.Hold, id string) (phase.Hold, bool) {
	for _, h := range holds {
		if h.ID == id {
			return h, true
		}
	}
	return phase.Hold{}, false
}

// PhaseFileOf is where f's phase file is, as a person reads it: the file in its repo.
func PhaseFileOf(f *formation.Formation) string {
	if f.Phase == nil {
		return ""
	}
	return f.Phase.File + " in " + f.Phase.Repo
}
