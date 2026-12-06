package gitread

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Only git's words for a refused login make a fetch's error the access
// finding; a lock, a network failure and a deadline stay what they were.
//
// What it costs when this fails: a stale lock or a dropped network blocks a
// start as a lost login, or a lost login starts an agent.
func TestOnlyARefusedLoginMakesAFetchErrorTheAccessFinding(t *testing.T) {
	for said, want := range map[string]bool{
		"git fetch: fatal: could not read Username for 'https://example.test': terminal prompts disabled":                                   true,
		"git fetch: remote: Invalid username or password.\nfatal: Authentication failed for 'https://example.test/me/acme/'":                true,
		"git fetch: me@example.test: Permission denied (publickey).":                                                                        true,
		"git fetch: fatal: unable to access 'https://example.test/me/acme/': The requested URL returned error: 403":                         true,
		"git fetch: error: cannot lock ref 'refs/remotes/origin/main': Unable to create '.git/refs/remotes/origin/main.lock': File exists.": false,
		"git fetch: fatal: unable to access 'https://example.test/': Could not resolve host: example.test":                                  false,
		"git fetch: fatal: unable to access 'https://example.test/': Failed to connect to example.test port 443: Connection refused":        false,
		"git fetch: fatal: Could not read from remote repository.":                                                                          false,
	} {
		err := markDenied(errors.New(said))
		if got := errors.Is(err, access.ErrDenied); got != want {
			t.Errorf("%q: denied is %v, want %v", said, got, want)
		}
		if err.Error() != said {
			t.Errorf("the words changed: %q", err.Error())
		}
	}
	if markDenied(nil) != nil || errors.Is(markDenied(context.DeadlineExceeded), access.ErrDenied) {
		t.Error("a deadline or nothing was marked")
	}
	var ref access.Refusal
	if !errors.As(markDenied(errors.New("git fetch: Permission denied (publickey).")), &ref) {
		t.Fatal("a refused login is no Refusal")
	}
	a := ref.(denied).Reading("me/acme")
	if a.Check != access.Git || a.Of != "me/acme" || a.Got != spec.No || !strings.HasPrefix(a.Detail, "fetch: Permission denied") {
		t.Errorf("the reading: %+v", a)
	}
}
