package contract

import (
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/account/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const apiSecret = "sk-made-up-0123456789"

// fakeCase is the fake with one account of each kind and a session each way.
func fakeCase(*testing.T) AccountCase {
	return AccountCase{
		Accounts: &fake.Accounts{
			Quotas: map[string]spec.Quota{
				"a1":  {Used: 40, Limit: 100, ResetAt: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), Confidence: "read"},
				"api": {None: true},
			},
			Bases: map[string]spec.Basis{"s1": {Class: "apikey:ACME_KEY", Units: "tokens"}},
			Known: []spec.Class{"subscription:a1", "apikey:ACME_KEY"},
			Others: map[string][]spec.Quota{"a1": {
				{Label: "a2", SevenDay: spec.Window{Read: true, Pct: 20}},
				{Label: "a3", Unread: "a3: the switcher has not read its usage"},
			}},
			Switched:  map[string]bool{"a1": true},
			Unmanaged: map[string]string{"plain": "plain is not an account the switcher manages"},
		},
		Readable: "a1", Unreadable: "gone", NoLimit: "api", Session: "s1", Unknown: "s2", Secret: apiSecret, Unmanaged: "plain",
	}
}

// The suite every Accounts reader is held to, run against the fake.
//
// What it costs when this fails: an account the switcher could not read
// counts as 0% used, a start goes ahead on room that is not known, and a
// credential reaches a log.
func TestAccount(t *testing.T) {
	Account(t, fakeCase)
}

// zeroed reads an unreadable account as 0, the fault the suite forbids:
// what could not be read is unread, never 0.
type zeroed struct{ spec.Accounts }

func (zeroed) Reading(string) (spec.Quota, error) { return spec.Quota{}, nil }

// bare is ErrUnread with no reason.
type bare struct{ spec.Accounts }

func (bare) Reading(string) (spec.Quota, error) { return spec.Quota{}, spec.ErrUnread }

// unknownIsAClass answers an unknown home with a class.
type unknownIsAClass struct{ spec.Accounts }

func (unknownIsAClass) Basis(string) (spec.Basis, error) {
	return spec.Basis{Class: "subscription:default", Units: "usd"}, nil
}

// leaky puts the variable's value in the class, the fault the suite forbids:
// a reader returns no credential.
type leaky struct{ spec.Accounts }

func (leaky) Basis(string) (spec.Basis, error) {
	return spec.Basis{Class: spec.Class("apikey:" + apiSecret), Units: "tokens"}, nil
}

// noneForUnread says none for an account it could not read.
type noneForUnread struct{ spec.Accounts }

func (noneForUnread) Reading(l string) (spec.Quota, error) {
	if l == "gone" {
		return spec.Quota{None: true}, nil
	}
	return spec.Quota{Used: 1, Limit: 2}, nil
}

// unmanagedIsUnread answers a home no switcher manages as unread.
type unmanagedIsUnread struct{ spec.Accounts }

func (unmanagedIsUnread) Movable(l string) ([]spec.Quota, bool, error) {
	return nil, false, fmt.Errorf("%w: %s is not managed", spec.ErrUnread, l)
}

// zeroOther lists an account it could move to that it never read.
type zeroOther struct{ spec.Accounts }

func (zeroOther) Movable(string) ([]spec.Quota, bool, error) {
	return []spec.Quota{{Label: "a2"}}, true, nil
}

// The suite fails the adapters it exists to catch: each fault below fails the
// promise named (and may fail a neighbour that reads the same answer).
//
// What it costs when this fails: the suite passes an adapter that reads an
// error as 0 or leaks a key, and holds nothing.
func TestAccountFailsTheFaultyAdapter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wrap    func(spec.Accounts) spec.Accounts
		promise string
	}{
		{"zero for unread", func(a spec.Accounts) spec.Accounts { return zeroed{a} }, "an account it cannot read is unread with a reason, never a zero"},
		{"unread with no reason", func(a spec.Accounts) spec.Accounts { return bare{a} }, "an account it cannot read is unread with a reason, never a zero"},
		{"none for unread", func(a spec.Accounts) spec.Accounts { return noneForUnread{a} }, "none is a declared answer, different from unread"},
		{"a class for an unknown home", func(a spec.Accounts) spec.Accounts { return unknownIsAClass{a} }, "a session whose home is unknown has an unread basis"},
		{"the key in the basis", func(a spec.Accounts) spec.Accounts { return leaky{a} }, "no method returns a credential"},
		{"unread for unmanaged", func(a spec.Accounts) spec.Accounts { return unmanagedIsUnread{a} }, "a home no switcher manages is unmanaged, never unread"},
		{"a zero to move to", func(a spec.Accounts) spec.Accounts { return zeroOther{a} }, "an account it could move a start to is read or says why, never a zero"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeCase(t)
			c.Accounts = tc.wrap(c.Accounts)
			for _, p := range accountPromises {
				if len(p.check(c)) == 0 && p.name == tc.promise {
					t.Errorf("promise %q passed a faulty adapter", p.name)
				}
			}
		})
	}
}
