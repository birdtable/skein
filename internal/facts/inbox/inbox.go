// Package inbox is how skein tells a running agent something without
// typing: a line appended to the
// agent's inbox file in skein's state folder, which the brief names in
// watchPaths, and which the agent's FileChanged hook, run with asyncRewake,
// delivers by exiting 2 with the text on stderr: "wakes Claude immediately
// even when the session is idle" (hooks, Limitations). FileChanged rides
// the OS's file events, which a loaded fseventsd drops, so the session's
// Stop hands over what is still held too, by blocking the stop with it.
// Nothing is typed into a terminal, and a dialog can never be
// answered by it.
package inbox

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	fwrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/kernel/paths"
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

// Judged is the ticket a held note is judged by when it is swept: its
// ticket, for a note that is not quiet and that a person or an agent sent;
// "" for any other, which no ticket takes out (#4013).
func (n Note) Judged() string {
	if n.Quiet || !n.FromSender() {
		return ""
	}
	return n.Ticket
}

// A drop is the line that withdraws the note it names: the inbox is only
// appended to, so a note leaves it by a line saying so, which Held and
// Pending read past.
type drop struct {
	Drop string    `json:"drop"`
	At   time.Time `json:"at"`
	Why  string    `json:"why,omitempty"`
}

// MaxText is the most of one note delivered: a note is a pointer, not a
// report.
const MaxText = 1000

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
	b, err := paths.BindingIn(d.State, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Dir(b), nil
}

// filePath is File's inbox: <state>/<project>/agents/<agent>/inbox.jsonl.
func filePath(d paths.Dirs, project, agent string) (string, error) {
	dir, err := folder(d, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "inbox.jsonl"), nil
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
func KeepBody(d paths.Dirs, project, agent, id, text string) (string, error) {
	path, err := BodyPath(d, project, agent, id)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return path, fwrite.File(path, []byte(text), fwrite.Mode(0o600))
}

// Post holds n for the agent in the wired Store, its text cut at MaxText
// and on one line, and a note with no id given one for its time.
func Post(d paths.Dirs, project, agent string, n Note) error {
	return postTo(store(), d, project, agent, n)
}

// postTo is Post into s.
func postTo(s Store, d paths.Dirs, project, agent string, n Note) error {
	if len(n.Text) > MaxText {
		n.Text = n.Text[:MaxText] + "…"
	}
	n.Text = strings.ReplaceAll(n.Text, "\n", " ")
	if n.ID == "" {
		n.ID = newID(n.At)
	}
	return s.Post(d, project, agent, n)
}

// Post is Store's: n appended to the agent's inbox file, 0600 in a 0700
// folder.
func (File) Post(d paths.Dirs, project, agent string, n Note) error {
	path, err := filePath(d, project, agent)
	if err != nil {
		return err
	}
	return post(path, n)
}

func post(path string, n Note) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return appendLine(path, b)
}

// appendWait is how long a line waits for another process's append to the
// inbox before it is refused, and its error returned.
const appendWait = 10 * time.Second

// appendLine adds line to the inbox at path through go-files' Append: held
// across processes, a torn last line ended first, a link at the name
// refused, and the inbox never moved aside, as its marks count lines from
// its start. The folder must be there.
func appendLine(path string, line []byte) error {
	return inRoot(path, func(ctx context.Context, root *os.Root, name string) error {
		return fwrite.Append(ctx, root, name, line, 0, fwrite.Unbounded())
	})
}

// inRoot runs fn on the inbox at path opened as its folder's root, under
// appendWait.
func inRoot(path string, fn func(ctx context.Context, root *os.Root, name string) error) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // fn's error is the one returned
	ctx, cancel := context.WithTimeout(context.Background(), appendWait)
	defer cancel()
	return fn(ctx, root, filepath.Base(path))
}

// Nudge writes the agent's watched file and holds no note, so a running
// session's FileChanged hook fires and delivers what is held: a note
// written while it started, or one its hook missed. It delivers nothing of
// its own.
func Nudge(d paths.Dirs, project, agent string) error {
	s := store()
	return s.Nudge(d, project, agent)
}

// Nudge is Store's: a line that is no note, appended to the inbox file.
func (File) Nudge(d paths.Dirs, project, agent string) error {
	path, err := filePath(d, project, agent)
	if err != nil {
		return err
	}
	return appendLine(path, []byte("{}"))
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

// HeldPast is Held without the notes up to line carried: those a start
// carried as its first prompt, which its session has read, whether or not
// its launch got as far as taking them.
func HeldPast(d paths.Dirs, project, agent string, carried int) ([]Note, int, error) {
	s := store()
	return s.Held(d, project, agent, carried)
}

// Held is Store's: the notes after the cursor and after line past that no
// drop line withdrew, and how many whole lines the inbox holds. It takes no lock:
// every line is one write, so a line another process is writing is either
// whole or torn, and a torn last line, with no newline yet, is not counted,
// so TakeTo can never mark it taken before it is whole.
func (File) Held(d paths.Dirs, project, agent string, past int) ([]Note, int, error) {
	path, err := filePath(d, project, agent)
	if err != nil {
		return nil, 0, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // skein's own state folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	data = data[:bytes.LastIndexByte(data, '\n')+1]
	done := max(readMark(path+".taken"), past)
	handed := readMark(path + handedSuffix)
	var out []Note
	dropped := map[string]bool{}
	s := bufio.NewScanner(bytes.NewReader(data))
	s.Buffer(make([]byte, 0, 4096), 64<<10)
	n := 0
	for s.Scan() {
		n++
		b := bytes.TrimSpace(s.Bytes())
		var d drop
		if json.Unmarshal(b, &d) == nil && d.Drop != "" {
			dropped[d.Drop] = true
			continue
		}
		var note Note
		if n > done && json.Unmarshal(b, &note) == nil && note.Text != "" {
			note.Redelivered = n <= handed
			out = append(out, note)
		}
	}
	out = slices.DeleteFunc(out, func(n Note) bool { return dropped[n.ID] })
	return out, n, s.Err()
}

// Drop withdraws the held note id from the agent's inbox, with why. A note
// already taken is not brought back by it, and not touched.
func Drop(d paths.Dirs, project, agent, id, why string, at time.Time) error {
	s := store()
	return s.Drop(d, project, agent, id, why, at)
}

// Drop is Store's: a line appended, so nothing already written changes.
func (File) Drop(d paths.Dirs, project, agent, id, why string, at time.Time) error {
	path, err := filePath(d, project, agent)
	if err != nil {
		return err
	}
	b, err := json.Marshal(drop{Drop: id, At: at.UTC(), Why: why})
	if err != nil {
		return err
	}
	return appendLine(path, b)
}

// TakeTo marks every note up to mark, from Held, delivered, once the wake
// that carries them is written. A note written
// after Held read is left for the FileChanged hook, and a mark below what
// is taken already takes nothing back.
func TakeTo(d paths.Dirs, project, agent string, mark int) error {
	s := store()
	return s.TakeTo(d, project, agent, mark)
}

// TakeTo is Store's: the taken mark beside the inbox file moved up.
func (File) TakeTo(d paths.Dirs, project, agent string, mark int) error {
	path, err := filePath(d, project, agent)
	if err != nil {
		return err
	}
	return moveMark(path, ".taken", mark)
}

// Pending is how many notes wait in the agent's inbox, not yet delivered,
// read without taking them: 0 for no inbox. The watch reads it to tell an
// agent idle with nothing to do from one with a note it never took.
func Pending(d paths.Dirs, project, agent string) (int, error) {
	return pendingIn(store(), d, project, agent)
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

// WaitingFor is the agent's Waiting, zero for no inbox.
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
// each, so Claude reads them as one system reminder.
func Wake(notes []Note) string {
	var b strings.Builder
	for _, n := range notes {
		tag := ""
		if n.Redelivered {
			tag = ", redelivered"
		}
		fmt.Fprintf(&b, NoteMark+" (%s, %s%s): %s\n", n.From, n.At.UTC().Format("15:04Z"), tag, n.Text)
	}
	return b.String()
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
// as not yet handed. A store that keeps the notes in the agent's folder
// moved them with the folder, and finds none left to move.
func Move(d paths.Dirs, project, from, to string) (int, error) {
	return moveIn(store(), d, project, from, to)
}

// moveIn is Move in s.
func moveIn(s Store, d paths.Dirs, project, from, to string) (int, error) {
	notes, mark, err := s.Held(d, project, from, 0)
	if err != nil || len(notes) == 0 {
		return 0, err
	}
	for _, n := range notes {
		n.Redelivered = false
		if err := s.Post(d, project, to, n); err != nil {
			return 0, err
		}
	}
	return len(notes), s.TakeTo(d, project, from, mark)
}

// Replace withdraws the notes held for agent that n's sender sent about
// n's ticket, now that a newer one stands for them, and returns them. A
// note with no ticket replaces nothing: only a sender who named the ticket
// says the two are about one thing.
func Replace(d paths.Dirs, project, agent string, n Note, at time.Time) ([]Note, error) {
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
		if err := Drop(d, project, agent, h.ID, "replaced by a newer note from "+n.From+" on "+n.Ticket, at); err != nil {
			return out, err
		}
		out = append(out, h)
	}
	return out, nil
}

// Kick appends a line that carries no note, so the agent's FileChanged hook
// fires and delivers the notes a focus held back. One kick stands
// until a note or the hook's take follows it, so a round that finds the
// notes still held writes no more.
func Kick(d paths.Dirs, project, agent string, at time.Time) error {
	s := store()
	return s.Kick(d, project, agent, at)
}

// Kick is Store's: a kick line appended to the inbox file unless its last
// line is one.
func (File) Kick(d paths.Dirs, project, agent string, at time.Time) error {
	path, err := filePath(d, project, agent)
	if err != nil {
		return err
	}
	kick := fmt.Appendf(nil, "{\"kick\":%q}", at.UTC().Format(time.RFC3339))
	// AppendAfter reads the last whole line and appends under Append's own
	// hold, so two kicks at once write one.
	return inRoot(path, func(ctx context.Context, root *os.Root, name string) error {
		return fwrite.AppendAfter(ctx, root, name, func(last []byte) ([]byte, error) {
			if bytes.HasPrefix(bytes.TrimSpace(last), []byte(`{"kick"`)) {
				return nil, nil
			}
			return kick, nil
		}, 0, fwrite.Unbounded())
	})
}
