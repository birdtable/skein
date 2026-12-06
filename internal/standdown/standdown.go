// Package standdown is the stand-down without typing, and the check for
// unsaved work before a close.
//
//  1. Request: skein stop writes agents/<agent>/standdown in the state
//     folder, naming the session it asks and a nonce.
//  2. Wake: the agent's FileChanged hook reads it and, once per nonce,
//     wakes the session with "stand down now"; a busy session's Stop hook
//     blocks its stop once per nonce with the same words. Each marks the
//     nonce, so a request is delivered once (internal/adapters/runtime/claude says
//     how Claude hears it).
//  3. Settle and check: stop waits for the session to be idle with the
//     request delivered, then reads the worktree. A dirty tree, unpushed
//     commits, or a tree it could not read are refused, with what is
//     unsaved, and the agent is left running.
//  4. Close: only then does the launcher close it, and the request goes.
//
// The request lives in skein's state folder, never the worktree.
// The brief names it in watchPaths, since Claude watches only a file that
// something names.
package standdown

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Schema is the request's shape.
const Schema = 1

// The files, in the agent's state folder.
const (
	RequestFile   = "standdown"
	deliveredFile = "standdown.delivered"
	blockedFile   = "standdown.blocked"
	refusedFile   = "standdown.refused"
)

// A Request is one stand-down asked of one session.
type Request struct {
	Schema  int       `json:"schema"`
	Session string    `json:"session"`
	Asked   time.Time `json:"asked"`
	By      string    `json:"by"`
	Nonce   string    `json:"nonce"`
}

// ErrNone is an agent with no stand-down asked.
var ErrNone = errors.New("no stand-down asked")

// errNoState is a request asked for under no state folder: the zero Dirs of
// a run that could not read skein's folders.
var errNoState = errors.New("skein's state folder is not known")

// agentDir is project's agent's folder under d's state folder, refused for
// the zero Dirs (#3455).
func agentDir(d paths.Dirs, project, agent string) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	p, err := paths.BindingIn(d.State, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Dir(p), nil
}

// Path is where project's agent's request is under d's state folder: the
// file the brief puts in watchPaths.
func Path(d paths.Dirs, project, agent string) (string, error) {
	dir, err := agentDir(d, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, RequestFile), nil
}

// Ask writes a request for session under d's state folder, or keeps the one
// already there for the same session, so asking twice is one stand-down. by
// is the caller. A request a stop already refused (Refused) is answered:
// asking again, once the phase changed or the work was saved, is a new
// request with a new nonce, or no hook would tell the session again and
// every later stop would read the old delivery as its own and refuse at once.
func Ask(d paths.Dirs, project, agent, session, by string, now time.Time) (Request, error) {
	if r, err := Read(d, project, agent); err == nil && r.Session == session && !marked(d, project, agent, refusedFile, r.Nonce) {
		return r, nil
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Request{}, err
	}
	r := Request{Schema: Schema, Session: session, Asked: now.UTC(), By: by, Nonce: hex.EncodeToString(b[:])}
	p, err := Path(d, project, agent)
	if err != nil {
		return Request{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return Request{}, err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return Request{}, err
	}
	for _, m := range []string{deliveredFile, blockedFile, refusedFile} {
		_ = os.Remove(filepath.Join(filepath.Dir(p), m))
	}
	if err := write.File(p, append(data, '\n'), write.Mode(0o600)); err != nil {
		return r, err
	}
	// The inbox is the second way in: a line with no text delivers no note,
	// and its FileChanged wakes the hook, which tells the request's own
	// session of it, where the request file's own did not fire.
	if in, err := spec.WiredInbox(); err == nil {
		_ = in.Post(d.State, project, agent, spec.InboxNote{ID: "standdown-" + r.Nonce, At: r.Asked, From: "skein"}) //nolint:errcheck // the request stands; the Stop block still delivers it
	}
	return r, nil
}

// Read is the agent's request under d's state folder: ErrNone without one,
// an error for one that does not read.
func Read(d paths.Dirs, project, agent string) (Request, error) {
	p, err := Path(d, project, agent)
	if err != nil {
		return Request{}, err
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state, at a path of checked names
	if errors.Is(err, fs.ErrNotExist) {
		return Request{}, ErrNone
	}
	if err != nil {
		return Request{}, err
	}
	var r Request
	if err := json.Unmarshal(b, &r); err != nil {
		return Request{}, fmt.Errorf("%s: %w", p, err)
	}
	if r.Schema != Schema || r.Nonce == "" {
		return Request{}, fmt.Errorf("%s is not a stand-down request this skein reads", p)
	}
	return r, nil
}

func marker(d paths.Dirs, project, agent, name string) (string, error) {
	dir, err := agentDir(d, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// marked is whether marker name holds nonce, on its first line.
func marked(d paths.Dirs, project, agent, name, nonce string) bool {
	first, _, ok := markLines(d, project, agent, name)
	return ok && first == nonce
}

// markLines are marker name's first line and the rest, false when it is
// not there or does not read.
func markLines(d paths.Dirs, project, agent, name string) (first, rest string, ok bool) {
	p, err := marker(d, project, agent, name)
	if err != nil {
		return "", "", false
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state
	if err != nil {
		return "", "", false
	}
	first, rest, _ = strings.Cut(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(first), strings.TrimSpace(rest), true
}

func mark(d paths.Dirs, project, agent, name, nonce string) error {
	return markWith(d, project, agent, name, nonce+"\n")
}

func markWith(d paths.Dirs, project, agent, name, body string) error {
	p, err := marker(d, project, agent, name)
	if err != nil {
		return err
	}
	return write.File(p, []byte(body), write.Mode(0o600))
}

// Refused marks r as a request a stop refused to close over unsaved work,
// so the next Ask makes a new one, and when: the time is written in
// the mark, from the clock the session's own idle time comes from.
func Refused(d paths.Dirs, project, agent string, r Request) error {
	return markWith(d, project, agent, refusedFile, r.Nonce+"\n"+time.Now().UTC().Format(time.RFC3339Nano)+"\n")
}

// RefusedAt is when a stop refused to close r over unsaved work, zero when
// none did or that could not be read. It is the time the mark holds, not the
// file's: a file's modification time comes from a coarser clock, up to a
// tick behind, and a refusal made just after the session went idle read as
// made before it, so the watch refused it again the next round. A
// mark from before the time was written is read by its file's time.
func RefusedAt(d paths.Dirs, project, agent string, r Request) time.Time {
	first, rest, ok := markLines(d, project, agent, refusedFile)
	if !ok || first != r.Nonce {
		return time.Time{}
	}
	if at, err := time.Parse(time.RFC3339Nano, rest); err == nil {
		return at
	}
	p, err := marker(d, project, agent, refusedFile)
	if err != nil {
		return time.Time{}
	}
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// Delivered is whether the wake or the block told the session of r.
func Delivered(d paths.Dirs, project, agent string, r Request) bool {
	return marked(d, project, agent, deliveredFile, r.Nonce)
}

// A Delivery is what a hook does with the request, for one session.
type Delivery int

// The answers.
const (
	Nothing Delivery = iota // not this session's, already told, or unread
	Tell                    // tell it now
)

// Deliver is whether the session should be told of the agent's request
// now, by the wake (FileChanged) or the block (Stop), and marks it told:
// each hook tells it once per nonce. Anything unread is Nothing: the hook
// only records, so it fails open.
func Deliver(d paths.Dirs, project, agent, session string, viaStop bool) (Delivery, Request) {
	r, err := Read(d, project, agent)
	if err != nil || r.Session != session || session == "" {
		return Nothing, r
	}
	name := deliveredFile
	if viaStop {
		name = blockedFile
	}
	if marked(d, project, agent, name, r.Nonce) {
		return Nothing, r
	}
	if mark(d, project, agent, name, r.Nonce) != nil {
		return Nothing, r
	}
	if viaStop {
		_ = mark(d, project, agent, deliveredFile, r.Nonce) //nolint:errcheck // the block tells it either way; the wake's mark only spares a second telling
	}
	return Tell, r
}

// Clear takes the request and its marks away, after a close.
func Clear(d paths.Dirs, project, agent string) error {
	dir, err := agentDir(d, project, agent)
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range []string{RequestFile, deliveredFile, blockedFile} {
		if err := os.Remove(filepath.Join(dir, m)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Unsaved is what a close is refused over, read from the worktree's git:
// "" for a clean, pushed tree. A count that could not be read is unsaved,
// never clean.
func Unsaved(st gitread.State, err error) string {
	switch {
	case err != nil:
		return "the worktree could not be read: " + err.Error()
	case st.Dirty == nil:
		return "the worktree's changes could not be read"
	case *st.Dirty > 0 && st.Unpushed != nil && *st.Unpushed > 0:
		return fmt.Sprintf("%s and %s on %s", english.Plural(*st.Dirty, "changed path", "changed paths"), english.Plural(*st.Unpushed, "commit not pushed", "commits not pushed"), st.Branch)
	case *st.Dirty > 0:
		return english.Plural(*st.Dirty, "changed path", "changed paths") + " not committed"
	case st.Unpushed == nil:
		why := st.Why
		if why == "" {
			why = "what is unpushed could not be read"
		}
		return why
	case *st.Unpushed > 0:
		return english.Plural(*st.Unpushed, "commit", "commits") + " on " + st.Branch + " not pushed"
	}
	return ""
}

// UnsavedIn is what a close of the session working in dir is refused over
// (Unsaved), and the state it read. A folder skein made for a
// throwaway, in no git working tree, holds nothing of anyone's to save; any
// folder git holds still counts its files, and one git cannot be read in
// still refuses (R3).
func UnsavedIn(ctx context.Context, dir string, made bool, read Reader) (string, State) {
	st, err := read(ctx, dir)
	if made {
		if _, top := gitread.Toplevel(ctx, dir); errors.Is(top, gitread.ErrNotARepo) {
			return "", st
		}
	}
	return Unsaved(st, err), st
}

// State is what a worktree's git holds, as gitread read it.
type State = gitread.State

// Reader reads a worktree's State.
type Reader func(ctx context.Context, dir string) (State, error)
