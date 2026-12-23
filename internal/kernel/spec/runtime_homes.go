package spec

// What a runtime answers about its config homes and how a person opens a
// session (#862): the three capabilities status, doctor, open and adopt reach
// beyond the session list, so none of them imports the runtime (P12).

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/environ"
)

// DefaultLabel is the default home's label.
const DefaultLabel = "default"

// A FoundTranscript is one transcript of a session: the home it is in, its
// path and its size in bytes.
type FoundTranscript struct {
	Home Home
	Path string
	Size int64
}

// A HomeReader finds a runtime's config homes and what is in them.
type HomeReader interface {
	// EnvHome is the home the environment e names, the default one under
	// home, the person's home folder skein read at its start.
	EnvHome(e environ.Env, home string) (Home, error)
	// HomesOf is found as homes, and each that could not be used, with why.
	HomesOf(found []ConfigHome) (homes []Home, unread []string)
	// IsSessionID is whether s is a whole session id.
	IsSessionID(s string) bool
	// ConversationIn is whether the home labelled label, "" for every home,
	// holds the conversation of session in cwd, or of one of also.
	ConversationIn(homes []Home, label, cwd, session string, also ...string) Tri
	// Find is every transcript of session in homes, and what could not be
	// looked in (R5).
	Find(homes []Home, session string) (found []FoundTranscript, unread []string)
}

// A HomeTrust says what a home has not accepted: each answers "" for nothing
// to say, and for a home it could not read.
type HomeTrust interface {
	// Untrusted is the root of dir's repository where every home was read
	// and none trusts it.
	Untrusted(ctx context.Context, git Git, homes []Home, dir string) string
	// UntrustedIn is the untrusted root of dir in the home labelled label.
	UntrustedIn(ctx context.Context, git Git, homes []Home, label, dir string) string
	// TrustedFolder is whether the home labelled label trusts dir by its own
	// key alone, read only: the trust a launcher that checks the exact folder
	// reads. Unread, with why, for a home it could not read.
	TrustedFolder(homes []Home, label, dir string) (Tri, error)
	// UnacceptedNote is what a start does about a mode's acceptance the home
	// labelled label has not made.
	UnacceptedNote(ctx context.Context, homes []Home, label, mode string) string
}

// A SessionOpener is how a person reaches a session in their own terminal.
type SessionOpener interface {
	// Openers are the runtime's own openers, beside the launchers'.
	Openers() Openers
	// Line is c as a person pastes it.
	Line(c Command) string
}

// RuntimeHomes is the home reader of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeHomes(name string) (HomeReader, error) {
	return runtimeCap(l, name, "config homes", func(c RuntimeCaps) HomeReader { return c.Homes })
}

// RuntimeTrust is the home trust of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeTrust(name string) (HomeTrust, error) {
	return runtimeCap(l, name, "home trust", func(c RuntimeCaps) HomeTrust { return c.Trust })
}

// RuntimeOpen is the session opener of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeOpen(name string) (SessionOpener, error) {
	return runtimeCap(l, name, "session opener", func(c RuntimeCaps) SessionOpener { return c.Open })
}

// UntrustedIn is the one runtime's HomeTrust.UntrustedIn, reached when it is
// called, for a command that keeps it as a seam.
func UntrustedIn(ctx context.Context, git Git, homes []Home, label, dir string) string {
	return Wired.Runtime("").Trust.UntrustedIn(ctx, git, homes, label, dir)
}

// UnacceptedNote is the one runtime's HomeTrust.UnacceptedNote, reached when
// it is called, for a command that keeps it as a seam.
func UnacceptedNote(ctx context.Context, homes []Home, label, mode string) string {
	return Wired.Runtime("").Trust.UnacceptedNote(ctx, homes, label, mode)
}

// EnvHome finds no home and fails with the stand-in's error.
func (m missingRuntime) EnvHome(environ.Env, string) (Home, error) { return Home{}, m.err }

// HomesOf uses no home: each is unread, with why.
func (m missingRuntime) HomesOf(found []ConfigHome) ([]Home, []string) {
	why := make([]string, 0, len(found))
	for _, h := range found {
		why = append(why, h.Label+": "+m.err.Error())
	}
	return nil, why
}

// IsSessionID takes no id.
func (missingRuntime) IsSessionID(string) bool { return false }

// ConversationIn looks in no home, so it is unread (R5).
func (missingRuntime) ConversationIn([]Home, string, string, string, ...string) Tri { return Unread }

// Find looks in no home, and says why.
func (m missingRuntime) Find([]Home, string) ([]FoundTranscript, []string) {
	return nil, []string{m.err.Error()}
}

// Untrusted says nothing: machine homes fail first, by name.
func (missingRuntime) Untrusted(context.Context, Git, []Home, string) string { return "" }

// UntrustedIn says nothing: machine homes fail first, by name.
func (missingRuntime) UntrustedIn(context.Context, Git, []Home, string, string) string { return "" }

// TrustedFolder reads no home, so it is unread (R5).
func (m missingRuntime) TrustedFolder([]Home, string, string) (Tri, error) { return Unread, m.err }

// UnacceptedNote says nothing: machine homes fail first, by name.
func (missingRuntime) UnacceptedNote(context.Context, []Home, string, string) string { return "" }

// Openers opens nothing.
func (missingRuntime) Openers() Openers { return nil }

// Line writes no line.
func (missingRuntime) Line(Command) string { return "" }
