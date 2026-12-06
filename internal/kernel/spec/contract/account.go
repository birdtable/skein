package contract

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An AccountCase is an Accounts reader and what the suite asks it.
type AccountCase struct {
	Accounts spec.Accounts
	// Readable is an account it can read; Unreadable one it cannot, and
	// NoLimit one that declares it has no limit to read.
	Readable, Unreadable, NoLimit string
	// Session is a session whose basis it knows; Unknown one whose home it
	// does not.
	Session, Unknown string
	// Secret is the value of the environment variable an apikey class
	// names. Nothing the reader returns may contain it: skein holds no credential.
	Secret string
	// Unmanaged is a home no switcher manages, "" for a reader that has
	// none to name.
	Unmanaged string
}

// Account checks spec.Accounts, one subtest per promise: an unreadable
// account or session is ErrUnread with a reason and an empty answer, never a
// zero; none is a declared answer, different from unread; and no method
// returns a credential.
func Account(t *testing.T, factory func(*testing.T) AccountCase) {
	t.Helper()
	for _, p := range accountPromises {
		t.Run(p.name, func(t *testing.T) {
			for _, f := range p.check(factory(t)) {
				t.Error(f)
			}
		})
	}
}

var accountPromises = []struct {
	name  string
	check func(AccountCase) []string
}{
	{"an account it cannot read is unread with a reason, never a zero", func(c AccountCase) []string {
		q, err := c.Accounts.Reading(c.Unreadable)
		switch {
		case err == nil:
			return []string{fmt.Sprintf("Reading(%q) = %+v and no error: an unreadable account is unread, not a zero", c.Unreadable, q)}
		case !errors.Is(err, spec.ErrUnread):
			return []string{fmt.Sprintf("Reading(%q) error %q is not ErrUnread", c.Unreadable, err)}
		case err.Error() == spec.ErrUnread.Error():
			return []string{fmt.Sprintf("Reading(%q) is ErrUnread with no reason", c.Unreadable)}
		case q != (spec.Quota{}):
			return []string{fmt.Sprintf("Reading(%q) = %+v beside ErrUnread, want the empty Quota", c.Unreadable, q)}
		}
		return nil
	}},
	{"none is a declared answer, different from unread", func(c AccountCase) []string {
		var out []string
		q, err := c.Accounts.Reading(c.NoLimit)
		if err != nil || !q.None {
			out = append(out, fmt.Sprintf("Reading(%q) = %+v, %v: an account with no limit is None and no error", c.NoLimit, q, err))
		}
		if _, err := c.Accounts.Reading(c.Unreadable); err == nil {
			out = append(out, "an unreadable account answered as if it had no limit")
		}
		if q, err := c.Accounts.Reading(c.Readable); err != nil || q.None {
			out = append(out, fmt.Sprintf("Reading(%q) = %+v, %v: a readable account is read, not none", c.Readable, q, err))
		}
		return out
	}},
	{"a session whose home is unknown has an unread basis", func(c AccountCase) []string {
		b, err := c.Accounts.Basis(c.Unknown)
		switch {
		case err == nil:
			return []string{fmt.Sprintf("Basis(%q) = %+v and no error: an unknown home is unread, not a class", c.Unknown, b)}
		case !errors.Is(err, spec.ErrUnread):
			return []string{fmt.Sprintf("Basis(%q) error %q is not ErrUnread", c.Unknown, err)}
		case b != (spec.Basis{}):
			return []string{fmt.Sprintf("Basis(%q) = %+v beside ErrUnread, want the empty Basis", c.Unknown, b)}
		}
		return nil
	}},
	{"a home no switcher manages is unmanaged, never unread", func(c AccountCase) []string {
		if c.Unmanaged == "" {
			return nil
		}
		others, switched, err := c.Accounts.Movable(c.Unmanaged)
		switch {
		case !errors.Is(err, spec.ErrUnmanaged):
			return []string{fmt.Sprintf("Movable(%q) = %v: a home no switcher manages is ErrUnmanaged", c.Unmanaged, err)}
		case errors.Is(err, spec.ErrUnread):
			return []string{fmt.Sprintf("Movable(%q) is ErrUnread too: unmanaged is a declared answer", c.Unmanaged)}
		case err.Error() == spec.ErrUnmanaged.Error():
			return []string{fmt.Sprintf("Movable(%q) is ErrUnmanaged with no reason", c.Unmanaged)}
		case len(others) > 0 || switched:
			return []string{fmt.Sprintf("Movable(%q) = %d accounts, switched %v, beside ErrUnmanaged", c.Unmanaged, len(others), switched)}
		}
		return nil
	}},
	{"an account it could move a start to is read or says why, never a zero", func(c AccountCase) []string {
		others, _, err := c.Accounts.Movable(c.Readable)
		if err != nil && !errors.Is(err, spec.ErrUnmanaged) {
			return []string{fmt.Sprintf("Movable(%q) of a readable account: %v", c.Readable, err)}
		}
		var out []string
		for i, o := range others {
			if o.Unread == "" && !o.None && !o.FiveHour.Read && !o.SevenDay.Read {
				out = append(out, fmt.Sprintf("Movable(%q)'s account %d (%q) has no window read and no reason: a zero", c.Readable, i, o.Label))
			}
		}
		return out
	}},
	{"no method returns a credential", func(c AccountCase) []string {
		if c.Secret == "" {
			return []string{"the case names no secret, so this checked nothing"}
		}
		var seen []string
		for _, k := range c.Accounts.Classes() {
			seen = append(seen, string(k))
		}
		for _, l := range []string{c.Readable, c.Unreadable, c.NoLimit} {
			q, err := c.Accounts.Reading(l)
			seen = append(seen, fmt.Sprintf("%+v", q))
			if err != nil {
				seen = append(seen, err.Error())
			}
		}
		for _, l := range []string{c.Readable, c.Unmanaged} {
			others, _, err := c.Accounts.Movable(l)
			seen = append(seen, fmt.Sprintf("%+v", others))
			if err != nil {
				seen = append(seen, err.Error())
			}
		}
		for _, s := range []string{c.Session, c.Unknown} {
			b, err := c.Accounts.Basis(s)
			seen = append(seen, string(b.Class), b.Units)
			if err != nil {
				seen = append(seen, err.Error())
			}
		}
		var out []string
		for _, s := range seen {
			if strings.Contains(s, c.Secret) {
				out = append(out, fmt.Sprintf("%q holds the credential's value", s))
			}
		}
		return out
	}},
}
