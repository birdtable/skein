// Package inbox is how skein tells a running agent something without
// typing: a note held in its fleet's inbox table, through the Engine, and a
// line appended to the agent's wake file in skein's state folder, which the
// brief names in watchPaths, and which the agent's FileChanged hook, run with asyncRewake,
// delivers by exiting 2 with the text on stderr: "wakes Claude immediately
// even when the session is idle" (hooks, Limitations). FileChanged rides
// the OS's file events, which a loaded fseventsd drops, so the session's
// Stop hands over what is still held too, by blocking the stop with it.
// Nothing is typed into a terminal, and a dialog can never be
// answered by it.
package inbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	fwrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// A Note is one message skein delivers: who it is about or from, and what.
type Note struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	From string    `json:"from"` // "skein", or the agent the note is about
	Text string    `json:"text"`
	// Quiet is a note that is told to an agent that runs, or comes with the
	// notes that wake it, and wakes nothing itself: Pending does not count it.
	Quiet bool `json:"quiet,omitempty"`
	// Ticket is the ticket the note is about, owner/repo#123, when its
	// sender named one, and Seen is that ticket's state when the note was
	// sent. A held note is dropped once the ticket closes or moves on from
	// Seen.
	Ticket string `json:"ticket,omitempty"`
	Seen   string `json:"seen,omitempty"`
	// Hold is the default focus length the note was sent under, "30m0s": while
	// the operator is focused on the agent the note waits, and with it the
	// notes behind it, so they keep their order. The value
	// reads a focus typed with no length of its own; any value holds.
	Hold string `json:"hold,omitempty"`
	// Decides is the ask an answer decides, its notice's key, and Opinion
	// the agent whose opinion it took: skein-engine keeps the answer as the
	// question's decision as it holds the note (skein send --decides).
	Decides string `json:"decides,omitempty"`
	Opinion string `json:"opinion,omitempty"`
	// Redelivered is set by Held, never written: a note an earlier delivery
	// handed out (Handed) and never confirmed (TakeTo), so the agent may
	// have read it already.
	Redelivered bool `json:"-"`
}

// FromSender is whether a person or an agent sent the note, through send
// or a held SendMessage, as against skein's own notes (a watch finding, a
// stand-down): only those have a sender to tell when one is dropped.
func (n Note) FromSender() bool {
	return strings.HasPrefix(n.ID, "send-") || strings.HasPrefix(n.ID, "msg-")
}

// Informs is whether the note only tells the session something: one a person
// or an agent sent. A note skein wrote itself is a blocker until it is
// marked otherwise, so it keeps the delivery it had.
func (n Note) Informs() bool { return n.FromSender() }

// AllInform is whether notes is not empty and every note in it informs: the
// delivery that is not a blocking error is for such a batch alone.
func AllInform(notes []Note) bool {
	return len(notes) > 0 && !slices.ContainsFunc(notes, func(n Note) bool { return !n.Informs() })
}

// Judged is the ticket a held note is judged by when it is swept: its
// ticket, for a note that is not quiet and that a person or an agent sent;
// "" for any other, which no ticket takes out.
func (n Note) Judged() string {
	if n.Quiet || !n.FromSender() {
		return ""
	}
	return n.Ticket
}

// MaxText is the most of one note delivered: a note is a pointer, not a
// report.
const MaxText = spec.InboxMaxText

// Long is whether text is over MaxText, counted in bytes as Post cuts: the
// one measure of a note's size, for send and for a held message.
func Long(text string) bool { return len(text) > MaxText }

// Pointer is the note that stands for a long one kept at path: its first
// line, cut short, and where the rest is.
func Pointer(text, path string) string {
	first, _, _ := strings.Cut(text, "\n")
	if r := []rune(strings.TrimSpace(first)); len(r) > 200 {
		first = string(r[:200]) + "…"
	}
	return fmt.Sprintf("%s (the whole note, %d characters, is in %s: read it)", strings.TrimSpace(first), utf8.RuneCountInString(text), path)
}

// Path is the file project's agent's FileChanged hook watches, which the
// wired Store writes whenever a note is held for the agent or its hook is
// nudged: <state>/<project>/agents/<agent>/ and the Store's name for it.
func Path(d paths.Dirs, project, agent string) (string, error) {
	s := store()
	return s.Watched(d, project, agent)
}

// folder is project's agent's folder under d's state folder, which holds
// what the inbox keeps on disk: <state>/<project>/agents/<agent>.
func folder(d paths.Dirs, project, agent string) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return paths.AgentIn(d.State, project, agent)
}

// errNoState is a Path asked under no state folder: the zero Dirs of a run
// that could not read skein's folders.
var errNoState = errors.New("skein's state folder is not known")

// MaxBody is the most of a long note send keeps: a brief, never a
// log.
const MaxBody = 1 << 20

// BodyID is the name a long note's text is kept under: "send-" and the
// first 12 hex digits of its SHA-256, so a dry run names the file its
// apply writes, and the same text sent again is one file.
func BodyID(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "send-" + hex.EncodeToString(sum[:6])
}

// BodyPath is where a long note's whole text is kept, in the agent's
// folder: <state>/<project>/agents/<agent>/notes/<id>.md, id as BodyID
// names it.
func BodyPath(d paths.Dirs, project, agent, id string) (string, error) {
	dir, err := folder(d, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "notes", id+".md"), nil
}

// KeepBody writes a long note's text at BodyPath, 0600 in a 0700 folder,
// for the pointer note that names it.
func KeepBody(ctx context.Context, d paths.Dirs, project, agent, id, text string) (string, error) {
	path, err := BodyPath(d, project, agent, id)
	if err != nil {
		return "", err
	}
	return path, act(ctx, func(context.Context) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return fwrite.File(path, []byte(text), fwrite.Mode(0o600))
	})
}

// act is do, a write to an inbox, as one act of ctx's step, the wake file
// with the row: refused once the step was left. ctx's end does not stop it,
// as a note says what happened already, and do bounds its own wait.
func act(ctx context.Context, do func(context.Context) error) error {
	return step.Act(context.WithoutCancel(ctx), do)
}

// Post holds n for the agent in the wired Store, its text cut at MaxText
// and on one line, and a note with no id given one for its time.
func Post(ctx context.Context, d paths.Dirs, project, agent string, n Note) error {
	return postTo(ctx, store(), d, project, agent, n)
}

// postTo is Post into s. A note with no text holds nothing: it is a
// nudge, which wakes the agent's hook and delivers what is held, as a
// stand-down request asks of it.
func postTo(ctx context.Context, s Store, d paths.Dirs, project, agent string, n Note) error {
	if n.Text == "" {
		if _, err := folder(d, project, agent); err != nil {
			return err
		}
		return act(ctx, func(ctx context.Context) error { return s.Nudge(ctx, d, project, agent) })
	}
	if len(n.Text) > MaxText {
		n.Text = n.Text[:MaxText] + "…"
	}
	n.Text = strings.ReplaceAll(n.Text, "\n", " ")
	if n.ID == "" {
		n.ID = newID(n.At)
	}
	return act(ctx, func(ctx context.Context) error { return s.Post(ctx, d, project, agent, n) })
}

// appendWait is how long a line waits for another process's append to the
// wake file before it is refused, and its error returned.
const appendWait = 10 * time.Second

// appendLine adds line to the wake file at path through go-files' Append:
// held across processes, a torn last line ended first, a link at the name
// refused, and the file never moved aside, so the hook watching it sees it
// grow. The folder must be there.
func appendLine(ctx context.Context, path string, line []byte) error {
	return inRoot(ctx, path, func(ctx context.Context, root *os.Root, name string) error {
		return fwrite.Append(ctx, root, name, line, 0, fwrite.Unbounded())
	})
}

// inRoot runs fn on the file at path opened as its folder's root, under
// appendWait.
func inRoot(ctx context.Context, path string, fn func(ctx context.Context, root *os.Root, name string) error) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // fn's error is the one returned
	ctx, cancel := context.WithTimeout(ctx, appendWait)
	defer cancel()
	return fn(ctx, root, filepath.Base(path))
}

// Nudge writes the agent's watched file and holds no note, so a running
// session's FileChanged hook fires and delivers what is held: a note
// written while it started, or one its hook missed. It delivers nothing of
// its own.
func Nudge(ctx context.Context, d paths.Dirs, project, agent string) error {
	s := store()
	return act(ctx, func(ctx context.Context) error { return s.Nudge(ctx, d, project, agent) })
}

// Held is the notes not yet delivered, oldest first, without taking them,
// and the mark TakeTo takes them up to. The cursor moves only once the
// wake that carries them is written: the FileChanged hook takes them after
// it has written its wake, and a woken agent, started with them as its
// first prompt (FileChanged fires only for a note written after its session
// started), once the launch succeeds. A hook cut off between the read and
// the wake leaves them held, to be read again.
func Held(d paths.Dirs, project, agent string) ([]Note, int, error) {
	return HeldPast(d, project, agent, 0)
}

// HeldPast is Held without the notes up to the mark carried: those a start
// carried as its first prompt, which its session has read, whether or not
// its launch got as far as taking them.
func HeldPast(d paths.Dirs, project, agent string, carried int) ([]Note, int, error) {
	s := store()
	return s.Held(d, project, agent, carried)
}

// Drop withdraws the held notes out names from the agent's inbox, with why. A
// note already taken is not brought back by it, and not touched.
func Drop(ctx context.Context, d paths.Dirs, project, agent string, out spec.LetGo) error {
	s := store()
	return act(ctx, func(ctx context.Context) error { return s.Drop(ctx, d, project, agent, out) })
}

// TakeTo marks every note up to mark, from Held, delivered, once the wake
// that carries them is written. A note written
// after Held read is left for the FileChanged hook, and a mark below what
// is taken already takes nothing back.
func TakeTo(ctx context.Context, d paths.Dirs, project, agent string, mark int) error {
	s := store()
	return act(ctx, func(ctx context.Context) error { return s.TakeTo(ctx, d, project, agent, mark) })
}

// Pending is how many notes wait in the agent's inbox, not yet delivered,
// read without taking them: 0 for none held. The watch reads it to tell an
// agent idle with nothing to do from one with a note it never took.
func Pending(d paths.Dirs, project, agent string) (int, error) {
	return pendingIn(store(), d, project, agent)
}

// PendingWithin is Pending that waits up to wait for the agent's inbox to
// empty where the wired Store can hold the read (Rows, at the Engine), and
// answers at once where it cannot.
func PendingWithin(d paths.Dirs, project, agent string, wait time.Duration) (int, error) {
	if s, ok := store().(interface {
		PendingWithin(paths.Dirs, string, string, time.Duration) (int, error)
	}); ok {
		return s.PendingWithin(d, project, agent, wait)
	}
	return Pending(d, project, agent)
}

// NoteWithin waits up to wait for a note that wakes the agent past the mark
// after, or for a nudge of its inbox, in one read the wired Store holds
// (Rows, at the Engine), and is the mark to wait past next.
// spec.ErrNoNoteWait where the Store holds none.
func NoteWithin(ctx context.Context, d paths.Dirs, project, agent string, after int, wait time.Duration) (int, error) {
	return noteWaiterOf(store()).NoteWithin(ctx, d, project, agent, after, wait)
}

// A noteWaiter is a Store that can hold a read for a note.
type noteWaiter interface {
	NoteWithin(ctx context.Context, d paths.Dirs, project, agent string, after int, wait time.Duration) (int, error)
}

// noteWaiterOf is s where it can hold a read for a note, else one that holds
// none.
func noteWaiterOf(s Store) noteWaiter {
	if w, ok := s.(noteWaiter); ok {
		return w
	}
	return noNoteWait{}
}

// noNoteWait is a Store that can't hold a read for a note.
type noNoteWait struct{}

func (noNoteWait) NoteWithin(_ context.Context, _ paths.Dirs, _, _ string, after int, _ time.Duration) (int, error) {
	return after, spec.ErrNoNoteWait
}

// pendingIn is Pending in s.
func pendingIn(s Store, d paths.Dirs, project, agent string) (int, error) {
	notes, _, err := s.Held(d, project, agent, 0)
	waiting := 0
	for _, n := range notes {
		if !n.Quiet {
			waiting++
		}
	}
	return waiting, err
}

// Waiting is the notes that wait in an agent's inbox, undelivered: how many,
// when the oldest was written and who wrote them, read without taking any.
// Quiet notes wake nothing and are not counted, as in Pending.
type Waiting struct {
	N     int
	Since time.Time
	From  []string
}

// WaitingFor is the agent's Waiting, zero for no note held.
func WaitingFor(d paths.Dirs, project, agent string) (Waiting, error) {
	notes, _, err := Held(d, project, agent)
	var w Waiting
	for _, n := range notes {
		if n.Quiet {
			continue
		}
		w.N++
		if w.Since.IsZero() || n.At.Before(w.Since) {
			w.Since = n.At
		}
		if n.From != "" && !slices.Contains(w.From, n.From) {
			w.From = append(w.From, n.From)
		}
	}
	return w, err
}

// NoteMark opens every note a wake delivers. The runtime shows a waking
// hook's words as a "Stop hook blocking error", which skein cannot relabel,
// so the words themselves say the error is a note, mail and not a failure.
const NoteMark = "skein note"

// Wake is what the FileChanged hook prints on stderr for notes: one line
// each, so Claude reads them as one system reminder. A note that an agent
// is near its context limit goes first, since its reader has minutes; the rest
// keep their order, and notes itself is left as it is.
func Wake(notes []Note) string {
	ordered := slices.Clone(notes)
	slices.SortStableFunc(ordered, func(x, y Note) int { return urgency(x) - urgency(y) })
	var b strings.Builder
	for _, n := range ordered {
		tag := ""
		if n.Redelivered {
			tag = ", redelivered"
		}
		fmt.Fprintf(&b, NoteMark+" (%s, %s%s): %s\n", n.From, n.At.UTC().Format("15:04Z"), tag, n.Text)
	}
	return b.String()
}

// urgency is n's place in a delivery, the lower the earlier: 0 for skein's own
// note that its sender, the agent it is about, is near its context limit. A
// note a person or an agent sent is never that, whatever it says.
func urgency(n Note) int {
	if !n.FromSender() && strings.HasPrefix(n.Text, n.From+" "+spec.ContextNearWords) {
		return 0
	}
	return 1
}

// HeldFrom is the notes still held for agent that from sent, oldest first:
// what a sender may list and withdraw.
func HeldFrom(d paths.Dirs, project, agent, from string) ([]Note, error) {
	notes, _, err := Held(d, project, agent)
	return slices.DeleteFunc(notes, func(n Note) bool { return n.From != from || !n.FromSender() }), err
}

// Move holds the notes still held for agent from for agent to, in their
// order, then takes them from from, and is how many moved: a renamed agent
// keeps what was sent to it. A note handed out and not taken is held again
// as not yet handed. It is one act of ctx's step, so no note is held for both.
func Move(ctx context.Context, d paths.Dirs, project, from, to string) (n int, err error) {
	err = act(ctx, func(ctx context.Context) (err error) {
		n, err = moveIn(ctx, store(), d, project, from, to)
		return err
	})
	return n, err
}

// moveIn is Move in s.
func moveIn(ctx context.Context, s Store, d paths.Dirs, project, from, to string) (int, error) {
	notes, mark, err := s.Held(d, project, from, 0)
	if err != nil || len(notes) == 0 {
		return 0, err
	}
	for _, n := range notes {
		n.Redelivered = false
		if err := s.Post(ctx, d, project, to, n); err != nil {
			return 0, err
		}
	}
	return len(notes), s.TakeTo(ctx, d, project, from, mark)
}

// Replace withdraws the notes held for agent that n's sender sent about
// n's ticket, now that a newer one stands for them, and returns them. A
// note with no ticket replaces nothing: only a sender who named the ticket
// says the two are about one thing.
func Replace(ctx context.Context, d paths.Dirs, project, agent string, n Note, at time.Time) ([]Note, error) {
	if n.Ticket == "" {
		return nil, nil
	}
	held, err := HeldFrom(d, project, agent, n.From)
	if err != nil {
		return nil, err
	}
	var out []Note
	for _, h := range held {
		if h.Ticket != n.Ticket || h.ID == n.ID || h.Quiet {
			continue
		}
		if err := Drop(ctx, d, project, agent, spec.LetGo{IDs: []string{h.ID}, At: at, Why: "replaced by a newer note from " + n.From + " on " + n.Ticket}); err != nil {
			return out, err
		}
		out = append(out, h)
	}
	return out, nil
}

// Kick writes the agent's watched file and holds no note, so its
// FileChanged hook fires and delivers the notes a focus held back.
func Kick(ctx context.Context, d paths.Dirs, project, agent string, at time.Time) error {
	s := store()
	return act(ctx, func(ctx context.Context) error { return s.Kick(ctx, d, project, agent, at) })
}
