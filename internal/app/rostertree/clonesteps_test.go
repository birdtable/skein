package rostertree

import (
	"slices"
	"strings"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// A clone that is not there: a person is asked to trust it only where
// trust_folders is off, a clone of theirs is suggested unless machine.toml
// names one, and git is not asked when nothing would use its answer.
//
// What it costs when this fails: setup tells a person to accept a dialog skein accepts itself, or a roster that turned trust off is never told to trust its clone.
func TestCloneStepsTrustOnlyWithTrustFoldersOff(t *testing.T) {
	t.Parallel()
	off := false
	asked := 0
	suggest := func() []string { asked++; return []string{"/src/acme"} }
	on := (&domainroster.Formation{}).CloneSteps("me/acme", "trust /clones/acme", suggest)
	if len(on) != 1 || !strings.HasPrefix(on[0], "suggested: your clone /src/acme is me/acme") {
		t.Errorf("trust on: %q", on)
	}
	got := (&domainroster.Formation{TrustFolders: &off}).CloneSteps("me/acme", "trust /clones/acme", suggest)
	if !slices.Contains(got, "trust /clones/acme") || len(got) != 2 {
		t.Errorf("trust off: %q", got)
	}
	named := (&domainroster.Formation{TrustFolders: &off, Clones: map[string]string{"me/acme": "/src/acme"}}).CloneSteps("me/acme", "trust /clones/acme", suggest)
	if len(named) != 1 || asked != 2 {
		t.Errorf("a named clone: %q, git asked %d times, want 2", named, asked)
	}
}
