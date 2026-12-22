package hooks

// A wake (D7, #952): when one watched file changes, Wake asks every
// watcher what it has for the session, not only the changed file's. In the
// live trial the runtime fired no FileChanged for the stand-down request of a
// session ten minutes old while the inbox beside it fired, so a
// stand-down also posts to the inbox, and the inbox's wake carries the
// request too. Each watcher tells once. The wake is a Reply, its text and
// exit 2; the edge writes it, and only then acks what was read: a
// hook cut off between the read and the wake leaves it to be told again.
//
// The inbox and the stand-down request are the two watchers. A stand-down is
// told once per request, by the wake or by the Stop's block, never both: a
// written wake marks it told, and the block tells only one not yet told.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	box "github.com/birdtable/skein/internal/facts/inbox" // the tests name a fake watcher inbox
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/talk"
)

// WakeExit is the exit a wake asks for: the runtime reads stderr and the
// session takes a turn.
const WakeExit = 2

// Woken is what Wake found: the Reply to write, and the watchers to ack once
// it is written.
type Woken struct {
	Reply spec.Reply
	ack   []Acker
}

// Wake asks each watcher in ws what it has for the session and wakes it
// once with all they say: a Reply with the wake text and exit 2, or the zero
// Reply when none said anything. It acks nothing: the caller writes the
// Reply, then calls Ack.
func Wake(e Env, in spec.Event, ws []Watcher) Woken {
	var w Woken
	var say []string
	for _, x := range ws {
		s, err := x.Wake(e, in)
		if err != nil || s == "" {
			continue
		}
		say = append(say, s)
		if a, ok := x.(Acker); ok {
			w.ack = append(w.ack, a)
		}
	}
	if len(say) > 0 {
		w.Reply = spec.Reply{Wake: strings.Join(say, ""), Exit: WakeExit}
	}
	return w
}

// Ack confirms each delivery Wake read, once its wake is written; never
// call it for a wake that was not.
func (w Woken) Ack(e Env) {
	for _, a := range w.ack {
		_ = a.Ack(e) //nolint:errcheck // an unconfirmed note is read again; a double wake is no loss
	}
}

// Inbox is the Watcher for skein's notes to an agent. It reads the notes
// held and takes them only in Ack, once the hook has written its wake.
type Inbox struct {
	// Dirs is skein's folders, which hold the inbox.
	Dirs paths.Dirs
	mark int
	// informs is whether every note the last Wake read only informs.
	informs bool
}

// Informs is whether every note the last Wake read only informs: a
// sender's words, which a Stop may hand the session as context where a
// blocker must block.
func (i *Inbox) Informs() bool { return i.informs }

// Name is inbox.
func (*Inbox) Name() string { return "inbox" }

// Path is the agent's inbox file.
func (i *Inbox) Path(project, agent string) (string, error) {
	return box.Path(i.Dirs, project, agent)
}

// Wake is the notes not yet delivered, left held until Ack. Notes that are
// all quiet wake nothing: they ask for nothing, and a wake is a turn the
// runtime labels a blocking error, so they wait and come with the next note
// that does ask.
func (i *Inbox) Wake(e Env, _ spec.Event) (string, error) {
	notes, mark, err := box.HeldPast(i.Dirs, e.Project, e.Agent, e.Carried)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(notes, func(n box.Note) bool { return !n.Quiet }) {
		return "", nil
	}
	if talk.Withholds(i.Dirs, e.Project, e.Agent, notes, time.Now()) {
		return "", nil // the operator has focused on it; the notes wait for the focus to end
	}
	i.mark = mark
	i.informs = box.AllInform(notes)
	_ = box.Handed(i.Dirs, e.Project, e.Agent, mark) //nolint:errcheck // unrecorded, a cut-off wake is redelivered unmarked; nothing is lost
	for _, n := range notes {
		if n.Hold != "" {
			_ = ledger.Append(i.Dirs, ledger.ReleasedLine(time.Now(), e.Project, e.Agent, n.ID, time.Since(n.At))) //nolint:errcheck // the note is delivered either way
		}
	}
	return box.Wake(notes), nil
}

// Ack takes the notes Wake read, now that their wake is written.
func (i *Inbox) Ack(e Env) error {
	return box.TakeTo(context.Background(), i.Dirs, e.Project, e.Agent, i.mark) //nolint:forbidigo // go.concurrency.1: the inbox bounds its own wait; a Watcher is handed no context, and a hook is no round's step
}

// StandDown is the stand-down request, as a Watcher. Says is the runtime
// the hook was handed, nil for one that wakes nothing (the brief reads only
// the watcher's Path). Told records each telling, nil nothing.
type StandDown struct {
	// Dirs is skein's folders, whose state folder holds the request: the
	// run's.
	Dirs paths.Dirs
	Says spec.StandDownSayer
	Told func(spec.Event, map[string]any)
}

// Words are what the session is told, "" when the hook has none.
func (s StandDown) Words() string {
	if s.Says == nil {
		return ""
	}
	return s.Says.StandDownWords()
}

// Name is "standdown".
func (StandDown) Name() string { return "standdown" }

// Path is the agent's request file.
func (s StandDown) Path(project, agent string) (string, error) {
	return marks.Path(s.Dirs, project, agent)
}

// Wake tells the session to stand down, once per request: it reads the
// request and marks nothing, and Ack marks it told once the wake is written,
// so a wake cut off before its write leaves it to the next wake or the
// Stop's block.
func (s StandDown) Wake(e Env, in spec.Event) (string, error) {
	words := s.Words()
	if words == "" {
		return "", nil
	}
	r, ok := tellable(s.Dirs, e, in.Session)
	if !ok {
		return "", nil
	}
	if s.Told != nil {
		s.Told(in, ToldData(r, "wake"))
	}
	return words + "\n" + AskedBy(r) + "\n", nil
}

// Ack marks the request told, now that the wake that carried it is written.
// A request asked again between the wake and Ack is a new nonce the session
// was not told of, and stays to be told.
func (s StandDown) Ack(e Env) error {
	r, err := marks.Read(s.Dirs, e.Project, e.Agent)
	if err != nil {
		return err
	}
	if _, ok := tellable(s.Dirs, e, r.Session); ok {
		marks.Deliver(s.Dirs, e.Project, e.Agent, r.Session, false)
	}
	return nil
}

// TellAtStop is whether a busy session's Stop is to be blocked with its
// request now, and the request, marked told: once per request, and never for
// one a wake already told.
func TellAtStop(d paths.Dirs, e Env, session string) (marks.Request, bool) {
	if r, ok := tellable(d, e, session); !ok {
		return r, false
	}
	t, r := marks.Deliver(d, e.Project, e.Agent, session, true)
	return r, t == marks.Tell
}

// tellable is the agent's request and whether session may be told of it:
// its own, not told yet, by the wake or the stop, and not refused by a stop,
// which answered it, so its session, left running, is never told again by it.
// Anything unread tells nothing.
func tellable(d paths.Dirs, e Env, session string) (marks.Request, bool) {
	r, err := marks.Read(d, e.Project, e.Agent)
	if err != nil || session == "" || r.Session != session || marks.Delivered(d, e.Project, e.Agent, r) ||
		!marks.RefusedAt(d, e.Project, e.Agent, r).IsZero() {
		return r, false
	}
	return r, true
}

// AskedBy is the line that names who asked for r and when, so a session can
// check it against skein status.
func AskedBy(r marks.Request) string {
	return fmt.Sprintf("skein: asked by %s at %s (request %s).", r.By, r.Asked.UTC().Format("2006-01-02 15:04Z"), r.Nonce)
}

// ToldData is the guard.decision line of a telling of r, via the wake or
// the stop: its cause, the request, so a false one can be traced.
func ToldData(r marks.Request, via string) map[string]any {
	return map[string]any{keyGuard: "standdown", keyDecision: "told", keyReason: "stand-down " + strings.TrimPrefix(AskedBy(r), "skein: "),
		"via": via, "by": r.By, "asked": r.Asked.UTC().Format(time.RFC3339), "nonce": r.Nonce}
}
