package phase

import (
	"fmt"
	"strings"
	"time"
)

// Rules are what a phase allows: its [states.<name>] table, field for field
// the roster's PhaseRules, which its reader converts. The small hook program
// links this package, so it names no roster.
type Rules struct {
	Roles, Repos []string
	Unattended   bool
	Ask, Tell    []string
	AskMode      string
}

// A Reading is the phase as one caller read it.
type Reading struct {
	// Configured is false for a project with no [phase]: always building,
	// the only default.
	Configured bool
	File       File
	// Rules is what skein.toml says the phase allows.
	Rules Rules
	// At is when the file was read from the remote.
	At time.Time
	// Stale is a reading off the clone's last fetch, the brief's fallback
	// when a fetch fails. A guard never takes one.
	Stale bool
	// Cached is a reading from skein's cache, read from the remote at At
	// and younger than max_age, not from the source on this call: what holds
	// a start then says so, with its age, since the remote may have moved
	// since.
	Cached bool
	// Err is why the phase is unread. A guard denies on it.
	Err error
}

// Judge is the reading of the phase file's bytes b, read at at, against the
// tables the roster has for its phases; where names the file, for an error.
// A file that is no phase file, or names a phase with no table, is unread.
func Judge(where string, b []byte, at time.Time, tables func(phase string) (Rules, bool)) Reading {
	r := Reading{Configured: true}
	file, err := Parse(b)
	if err != nil {
		r.Err = fmt.Errorf("%s: %w", where, err)
		return r
	}
	rules, ok := tables(file.Phase)
	if !ok {
		r.Err = fmt.Errorf("the phase is %q, and skein.toml has no [states.%s] saying what it allows", file.Phase, file.Phase)
		return r
	}
	r.File, r.Rules, r.At = file, rules, at
	return r
}

// Young is whether a phase read at at still serves at now: younger than
// maxAge, and not read in the future, which a clock set back makes it.
func Young(at, now time.Time, maxAge time.Duration) bool {
	age := now.Sub(at)
	return age >= 0 && age < maxAge
}

// Known is a reading that holds a phase and its rules.
func (r Reading) Known() bool { return r.Err == nil }

// Unattended is a configured phase that runs with nobody watching.
func (r Reading) Unattended() bool { return r.Configured && r.Err == nil && r.Rules.Unattended }

// MayAsk is whether agent, of kind, may ask a person in this phase: any
// agent when the phase is attended or there is none, and in an unattended
// phase only one its ask names, by name or by kind.
func (r Reading) MayAsk(agent, kind string) bool {
	return !r.Unattended() || holds(r.Rules.Ask, agent) || holds(r.Rules.Ask, kind)
}

// RepoAllowed is whether the phase lets a gated command reach repo.
func (r Reading) RepoAllowed(repo string) bool {
	return !r.Configured || (r.Err == nil && holds(r.Rules.Repos, repo))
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
		if holds(l, "") {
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
