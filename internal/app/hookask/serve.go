package hookask

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Ports are what the small hook program runs over, each handed in by its
// main: the environment, the streams, whether it runs elevated, skein's
// state folder, the Engine of a state folder, and HandOff, skein's own hook
// run on the same hook line with in as its stdin and h, where set, the ask
// it is handed; Look, that same line run with EnvLook set, which looks once
// and waits for nothing; and Wait, the wait at a stop of a session under a
// state folder, its Look left out.
type Ports struct {
	Getenv   func(string) string
	In       io.Reader
	Out, Err io.Writer
	Elevated bool
	State    func() (string, error)
	Engine   func(state string) spec.EngineHook
	HandOff  func(in io.Reader, h *Handed) int
	Look     func(in io.Reader) int
	Wait     func(state string, env Env) Waiting
	Now      func() time.Time
}

// closed are the guards that fail closed (guard.Tools' Closed kind).
var closed = guard.ClosedTools() //nolint:gochecknoglobals // read once, as internal/hook's Closed is

// Alone is whether the entry for event and guard answers alone when the
// Engine is up but gives no answer in time: every tool call's entry but the
// closed guards'.
func Alone(event, guardWord string) bool {
	_, c := closed[guardWord]
	return event == EvPreToolUse && !c
}

// Serve is the small hook program on args, within ctx, `hook <runtime> <event>
// [guard]`, and its exit status. It answers what skein's own hook would
// answer without deciding anything itself: a runtime other than its own and
// a session skein did not start on a plain entry are 0, as skein's hook has
// them; an entry put to the Engine is asked, and its answer written out as
// it is. The wait at a stop it runs itself (serveWait). Everything else, and
// an ask the Engine gave no answer, is handed to skein's own hook (HandOff),
// which decides it as it decides its own (R9).
func Serve(ctx context.Context, args []string, p Ports) int {
	if len(args) < 3 || len(args) > 4 || args[0] != "hook" {
		return p.HandOff(p.In, nil)
	}
	runtime, event, guardWord := args[1], args[2], ""
	if len(args) == 4 {
		guardWord = args[3]
	}
	if runtime != Runtime {
		drain(p.In)
		return 0
	}
	env := EnvFrom(p.Getenv)
	if event == EvStop && guardWord == WaitAtStop && !p.Elevated {
		return serveWait(ctx, env, p)
	}
	if !env.Skein() && guardWord == "" && !Own(event, guardWord) {
		drain(p.In)
		return 0 // skein's hook records nothing for a session it did not start
	}
	if p.Elevated || !env.Skein() || Own(event, guardWord) {
		return p.HandOff(p.In, nil)
	}
	state, err := p.State()
	if err != nil || !filepath.IsAbs(state) {
		return p.HandOff(p.In, nil) // skein's hook says what it could not read
	}
	now := p.Now()
	by := now.Add(time.Duration(Budget(event, guardWord))*time.Second - Margin)
	payload, err := io.ReadAll(p.In)
	if err != nil {
		return p.HandOff(bytes.NewReader(nil), &Handed{Cause: CauseUnread, Text: err.Error(), By: by})
	}
	ctx, cancel := context.WithDeadline(ctx, by)
	defer cancel()
	id := unsent.NewID(now)
	a := Ask(ctx, p.Engine(state), Question{Runtime: runtime, Event: event, Guard: guardWord, Payload: payload,
		Env: env, ID: id, Started: now, Alone: Alone(event, guardWord)}, Default())
	if h := Hand(id, a, by); h != nil {
		return p.HandOff(bytes.NewReader(payload), h)
	}
	_, _ = p.Out.Write(a.Answer.Stdout) //nolint:errcheck // a stream the runtime closed has no one left to tell
	_, _ = p.Err.Write(a.Answer.Stderr) //nolint:errcheck // the same
	return a.Answer.Exit
}

// drain reads in to its end, so the runtime's write of the payload never
// meets a closed pipe.
func drain(in io.Reader) {
	if in != nil {
		_, _ = io.Copy(io.Discard, in) //nolint:errcheck // what is left unread is no one's
	}
}
