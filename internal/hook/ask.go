package hook

// A hook's question answered by another process than the hook's own: the
// engine runs the code the hook runs, over the question's payload and what
// the session's environment said of itself.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrHooksOwn is a question only the hook's own process answers: a wake or a
// wait, which stands as that process, a session start, which writes the env
// file the runtime named in its environment, and a watched file's change,
// whose delivery the process that told it acknowledges.
var ErrHooksOwn = errors.New("only the hook's own process answers this")

// Answer is the answer to ask as Run gives it, under the entry's budget and
// within ctx: what the hook is to print, its exit status, and the decision
// those say. d is the answering process's stores and writers, as Machine
// makes them; its streams and its Env are replaced by the question's, and
// says is the asking runtime's words for a stand-down.
func Answer(ctx context.Context, ask spec.HookAsk, d Deps, says spec.StandDownSayer) (spec.HookAnswer, error) {
	if hooksOwn(ask.Event, ask.Guard) {
		return spec.HookAnswer{}, ErrHooksOwn
	}
	out, errw := &answerStream{}, &answerStream{}
	why := &refusal{}
	c := ask.Caller
	d.Env = Env{Project: c.Project, Agent: c.Agent, StartID: c.StartID, InstanceOf: c.InstanceOf, Config: c.Config,
		Home: c.Home, Account: c.Account, AccountBy: c.AccountBy, Contract: c.LaunchContract, Run: c.Run, PID: c.PID, Carried: c.Carried}
	d.Ctx, d.In, d.Out, d.Err = ctx, bytes.NewReader(ask.Payload), out, errw
	d.Engine = nil    // the answering process is the one asked
	d.Handed = nil    // and nothing was handed to it
	d.answers(ask.ID) //nolint:contextcheck // ctx goes in d.Ctx, which every line written reads
	if encode := d.Encode; encode != nil {
		d.Encode = func(event string, r spec.Reply, w io.Writer) error {
			why.say(r.StopBlock)
			why.say(r.Deny) // a permission dialog refused
			return encode(event, r, w)
		}
	}
	if deny := d.EncodeDeny; deny != nil {
		d.EncodeDeny = func(r spec.Reply, o, e io.Writer) int {
			why.say(r.Deny)
			return deny(r, o, e)
		}
	}
	var code int
	if ask.AloneAfter > 0 && alone(ask.Event, ask.Guard) {
		code = answerAlone(ask.Runtime, ask.Event, ask.Payload, unasked{ask.ID, ask.AloneAfter, reasons.CauseEngineSlow}, d.Told(says)) //nolint:contextcheck // ctx goes in d.Ctx, which every guard reads
	} else {
		code = Run(ask.Runtime, ask.Event, ask.Guard, d.Told(says)) //nolint:contextcheck // ctx goes in d.Ctx, which Run reads
	}
	a := spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow, Stdout: out.take(), Stderr: errw.take(), Exit: code}
	if reason := why.take(); reason != "" {
		a.Decision, a.Reason = spec.HookRefuse, reason
	}
	return a, nil
}

// An answerStream holds what Run writes until the answer is taken. Run stops
// waiting at its deadline while its work may still be writing, so later
// writes are dropped.
type answerStream struct {
	mu    sync.Mutex
	b     bytes.Buffer
	taken bool
}

func (s *answerStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.taken {
		_, _ = s.b.Write(p)
	}
	return len(p), nil
}

func (s *answerStream) take() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taken = true
	return s.b.Bytes()
}

// A refusal is why Run's answer refused, "" while it has not.
type refusal struct {
	mu  sync.Mutex
	why string
}

func (r *refusal) say(why string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if why != "" {
		r.why = why
	}
}

func (r *refusal) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.why
}
