// Package apikey is the Accounts reader for an API key's billing class: a
// key pays per token, with no window to read. The class, apikey:<NAME>, is
// present while the variable NAME is set and not empty in the environment
// of the process that would run the agent, and absent when it is not. The
// key's value is read only to see that it is there, and is never returned,
// kept or logged (R6).
package apikey

import (
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Units is what an apikey basis is counted in.
const Units = "tokens"

// Accounts reads one key's class by its variable's name.
type Accounts struct {
	// Env is the variable the key is in, such as ACME_MODEL_KEY.
	Env string
	// Lookup reads the environment the agent would run in: os.LookupEnv
	// where nil.
	Lookup func(string) (string, bool)
}

var _ spec.Accounts = (*Accounts)(nil)

// Class is the key's billing class, apikey:<Env>: its name, never its
// value. It is the account's label too.
func (a *Accounts) Class() spec.Class { return spec.Class("apikey:" + a.Env) }

// present is whether the variable is set and not empty. The value lives
// only inside this call: only its length is looked at.
func (a *Accounts) present() bool {
	if a.Env == "" {
		return false
	}
	lookup := a.Lookup
	if lookup == nil {
		lookup = os.LookupEnv
	}
	v, ok := lookup(a.Env)
	return ok && len(v) > 0
}

// absent is why the class is not there, as an unread error.
func (a *Accounts) absent(what string) error {
	if a.Env == "" {
		return fmt.Errorf("%w: %s: the reader names no variable", spec.ErrUnread, what)
	}
	return fmt.Errorf("%w: %s: %s is not set", spec.ErrUnread, what, a.Env)
}

// Classes is the key's class while its variable is set, and none while it
// is not.
func (a *Accounts) Classes() []spec.Class {
	if !a.present() {
		return nil
	}
	return []spec.Class{a.Class()}
}

// Reading is none for the key's class while its variable is set: a key has
// no quota to read. Unset, or another label, is unread.
func (a *Accounts) Reading(label string) (spec.Quota, error) {
	switch {
	case label != string(a.Class()) || a.Env == "":
		return spec.Quota{}, fmt.Errorf("%w: account %q is not %s", spec.ErrUnread, label, a.Class())
	case !a.present():
		return spec.Quota{}, a.absent("account " + label)
	}
	return spec.Quota{None: true}, nil
}

// Basis is the key's class, counted in tokens, while its variable is set,
// and unread while it is not.
func (a *Accounts) Basis(session string) (spec.Basis, error) {
	if !a.present() {
		return spec.Basis{}, a.absent("session " + session)
	}
	return spec.Basis{Class: a.Class(), Units: Units}, nil
}

// Movable is no account to move to for the key's class: a key is pinned to
// itself. Unset, or another label, is unread, as Reading says.
func (a *Accounts) Movable(label string) ([]spec.Quota, bool, error) {
	if _, err := a.Reading(label); err != nil {
		return nil, false, err
	}
	return nil, false, nil
}
