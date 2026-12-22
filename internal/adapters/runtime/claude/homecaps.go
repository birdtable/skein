package claude

// The capabilities of Claude's config homes, as spec names them: each
// is the function of its name here.

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// homeCaps is Claude's HomeReader, HomeTrust and SessionOpener.
type homeCaps struct{}

// EnvHome is envHome.
func (homeCaps) EnvHome(e environ.Env, home string) (Home, error) { return envHome(e, home) }

// HomesOf is HomesOf.
func (homeCaps) HomesOf(found []spec.ConfigHome) ([]Home, []string) { return HomesOf(found) }

// IsSessionID is IsSessionID.
func (homeCaps) IsSessionID(s string) bool { return IsSessionID(s) }

// ConversationIn is ConversationIn.
func (homeCaps) ConversationIn(homes []Home, label, cwd, session string, also ...string) spec.Tri {
	return ConversationIn(homes, label, cwd, session, also...)
}

// Find is Find.
func (homeCaps) Find(homes []Home, session string) ([]Found, []string) { return Find(homes, session) }

// Untrusted is Untrusted.
func (homeCaps) Untrusted(ctx context.Context, git spec.Git, homes []Home, dir string) string {
	return Untrusted(ctx, git, homes, dir)
}

// UntrustedIn is UntrustedIn.
func (homeCaps) UntrustedIn(ctx context.Context, git spec.Git, homes []Home, label, dir string) string {
	return UntrustedIn(ctx, git, homes, label, dir)
}

// TrustedFolder is TrustedExact in the home labelled label: unread, with why, where no home
// has that label.
func (homeCaps) TrustedFolder(homes []Home, label, dir string) (spec.Tri, error) {
	for _, h := range homes {
		if h.Label == label {
			return TrustedExact(h, dir)
		}
	}
	return spec.Unread, fmt.Errorf("no config home is labelled %q", label)
}

// UnacceptedNote is UnacceptedNote.
func (homeCaps) UnacceptedNote(ctx context.Context, homes []Home, label, mode string) string {
	return UnacceptedNote(ctx, homes, label, mode)
}

// Openers is Openers.
func (homeCaps) Openers() spec.Openers { return Openers() }

// Line is Line.
func (homeCaps) Line(c spec.Command) string { return Line(c) }

// examiner is Claude's RuntimeMaker and Examiner.
type examiner struct{}

// Make is a Claude over what its calls read.
func (examiner) Make(alive spec.Liveness, homes []Home, git spec.Git) spec.Runtime {
	return &Claude{Alive: alive, Homes: homes, Git: git}
}

// TestedVersions is Tested.
func (examiner) TestedVersions() []string { return Tested }

// Declared is Declared.
func (examiner) Declared() spec.Caps { return Declared() }

// HomeSettings is ReadSettings as Report prints it.
func (examiner) HomeSettings(dir string) ([]spec.Setting, bool, error) {
	s, err := ReadSettings(dir)
	if err != nil && !errors.Is(err, ErrNoSettings) {
		return nil, false, err
	}
	return s.Report(), s.AutoContinue != nil && !*s.AutoContinue, nil
}
