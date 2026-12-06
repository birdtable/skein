package none

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/account/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// madeUpValue stands for the value of a key's variable: nothing a reader
// returns may hold it (R6).
const madeUpValue = "sk-made-up-0123456789"

// local is a home with no reader declared, and its declared class.
var local = &Accounts{Homes: []string{"local"}, Declared: []spec.Class{"local:http://127.0.0.1:11434"}}

// Ruling 51: a home with no reader declared reads none, with no error and
// nothing else set; Classes are its declared classes, a copy; a label that
// is not its home, and any session's basis, are unread with a reason,
// never none (R5).
//
// What it costs when this fails: the account guard guesses "no reader" from
// a nil, or an account nobody read passes as one with no limit.
func TestNone(t *testing.T) {
	if q, err := local.Reading("local"); err != nil || q != (spec.Quota{None: true}) {
		t.Errorf("Reading(local) = %+v, %v, want none and no error", q, err)
	}
	for _, label := range []string{"a1", "", "LOCAL"} {
		q, err := local.Reading(label)
		if !errors.Is(err, spec.ErrUnread) || q != (spec.Quota{}) || !strings.Contains(err.Error(), `"`+label+`"`) {
			t.Errorf("Reading(%q) = %+v, %v, want unread naming it", label, q, err)
		}
	}
	got := local.Classes()
	if !slices.Equal(got, []spec.Class{"local:http://127.0.0.1:11434"}) {
		t.Errorf("Classes = %v", got)
	}
	got[0] = "changed"
	if local.Classes()[0] == "changed" {
		t.Error("Classes hands out its own slice")
	}
	if b, err := local.Basis("s1"); !errors.Is(err, spec.ErrUnread) || b != (spec.Basis{}) {
		t.Errorf("Basis = %+v, %v, want unread", b, err)
	}
}

// selected is the readers as the machine selects them: none for the homes
// it holds, and the declared reader for every other.
type selected struct {
	none *Accounts
	read spec.Accounts
}

func (s selected) Reading(label string) (spec.Quota, error) {
	if slices.Contains(s.none.Homes, label) {
		return s.none.Reading(label)
	}
	return s.read.Reading(label)
}

func (s selected) Classes() []spec.Class {
	return append(s.read.Classes(), s.none.Classes()...)
}

func (s selected) Basis(session string) (spec.Basis, error) { return s.read.Basis(session) }

func (s selected) Movable(label string) ([]spec.Quota, bool, error) {
	if slices.Contains(s.none.Homes, label) {
		return s.none.Movable(label)
	}
	return s.read.Movable(label)
}

// The Account suite holds none where the machine selects it, beside a
// reader that is declared: its home is the suite's account with no limit,
// distinct from one that cannot be read. The suite asks for a readable
// account too, which no none answer is, so the declared reader is the fake.
//
// What it costs when this fails: none passes the guard as an account that
// could not be read, or the reverse.
func TestNoneKeepsTheAccountContract(t *testing.T) {
	contract.Account(t, func(*testing.T) contract.AccountCase {
		read := &fake.Accounts{
			Quotas: map[string]spec.Quota{"a1": {Used: 40, Limit: 100, ResetAt: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), Confidence: "read"}},
			Bases:  map[string]spec.Basis{"s1": {Class: "subscription:a1", Units: "usd"}},
			Known:  []spec.Class{"subscription:a1"},
		}
		return contract.AccountCase{Accounts: selected{none: local, read: read},
			Readable: "a1", Unreadable: "gone", NoLimit: "local", Session: "s1", Unknown: "s2", Secret: madeUpValue, Unmanaged: "local"}
	})
}
