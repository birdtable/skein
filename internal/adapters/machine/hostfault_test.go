package machine

import (
	"errors"
	"os"
	"testing"
)

// #3606: the lookup this machine answers is "", and one the OS refuses is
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
	if got := userLookup(501, refused); got != "user: lookup userid 501: error 141" {
		t.Errorf("a refused lookup: %q", got)
	}
}
