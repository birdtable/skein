package machine

import (
	"errors"
	"os"
	"testing"
)

// The lookup this machine answers is "", and one the OS refuses is
// its error, so doctor and the watch can name the fault.
//
// What it costs when this fails: a host whose user lookups fail reads as
// healthy, and each seat diagnoses its own broken command.
func TestUserLookupSaysWhatTheOSAnswered(t *testing.T) {
	t.Parallel()
	if got := UserLookup(os.Getuid()); got != "" {
		t.Fatalf("this machine's own user: %q", got)
	}
	refused := func(string) error { return errors.New("user: lookup userid 501: error 141") }
	if got := userLookup("501", refused); got != "user: lookup userid 501: error 141" {
		t.Errorf("a refused lookup: %q", got)
	}
}

// On a system that numbers no users the lookup is of this account by the
// id the system keeps for it, never of user -1, and a refused one is still
// said.
//
// What it costs when this fails: doctor reports a host fault on every
// healthy machine of that kind, and a person reboots for nothing.
func TestWithNoUserNumberTheLookupIsOfThisAccount(t *testing.T) {
	t.Parallel()
	if got := UserLookup(-1); got != "" {
		t.Errorf("this account, asked for with no user number: %q", got)
	}
	var asked string
	keep := func(id string) error { asked = id; return nil }
	if got := userLookup("S-1-5-21-1-2-3-1001", keep); got != "" || asked != "S-1-5-21-1-2-3-1001" {
		t.Errorf("the lookup asked for %q and said %q", asked, got)
	}
	if asked == "-1" || asked == "" {
		t.Errorf("the lookup asked for %q, which is nobody", asked)
	}
}
