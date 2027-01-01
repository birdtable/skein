package hookask

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// engine answers each ask with answer or err and keeps what it was asked.
type engine struct {
	answer spec.HookAnswer
	err    error
	asks   []spec.HookAsk
}

func (e *engine) AskHook(_ context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	e.asks = append(e.asks, ask)
	return e.answer, e.err
}

// served is one run of Serve: its exit status, its streams, and the hand-off
// it made, if any, with the stdin it handed on.
type served struct {
	code     int
	out, err string
	handed   bool
	h        *Handed
	in       string
	engine   *engine
}

// serve runs Serve on args, with env as the environment, payload on stdin
// and e as the Engine of every state folder.
func serve(t *testing.T, args []string, env map[string]string, payload string, e *engine, elevated bool) served {
	t.Helper()
	var out, errw bytes.Buffer
	s := served{engine: e}
	p := Ports{
		Getenv: func(k string) string { return env[k] }, In: strings.NewReader(payload), Out: &out, Err: &errw,
		Elevated: elevated,
		State:    func() (string, error) { return filepath.Abs("/state/skein") },
		Engine:   func(string) spec.EngineHook { return e },
		HandOff: func(in io.Reader, h *Handed) int {
			b, _ := io.ReadAll(in)
			s.handed, s.h, s.in = true, h, string(b)
			return 7
		},
		Now: time.Now,
	}
	s.code = Serve(t.Context(), args, p)
	s.out, s.err = out.String(), errw.String()
	return s
}

// skeins is a session skein started.
var skeins = map[string]string{"SKEIN_FLEET": "acme", "SKEIN_AGENT": "builder-2", "SKEIN_RUN": "r1", "SKEIN_CONFIG": "3f2a"} //nolint:gochecknoglobals // the tests' one session

// The small hook program answers itself only what skein's own hook answers
// without reading anything (another runtime, a plain entry of a session
// skein did not start), asks the Engine for every entry of a session skein
// started that is not skein's own, writes its answer as it is, and hands
// every other line to skein, its stdin untouched.
//
// What it costs when this fails: a session skein did not start pays for
// skein on every tool call, an entry skein's hook answers itself (the
// brief, a watched file's change) is put to the Engine, which refuses it, or the
// Engine's refusal never reaches the session.
func TestTheSmallProgramAnswersAsksOrHandsOn(t *testing.T) {
	t.Parallel()
	answer := spec.HookAnswer{Stdout: []byte(`{"decision":"block"}`), Stderr: []byte("held"), Exit: 2}
	for name, c := range map[string]struct {
		args          []string
		env           map[string]string
		elevated      bool
		code          int
		asked, handed bool
	}{
		"another runtime":                      {args: []string{"hook", "codex", "PreToolUse"}, env: skeins, code: 0},
		"a plain entry, no skein session":      {args: []string{"hook", "claude", "PreToolUse"}, code: 0},
		"a guard, no skein session":            {args: []string{"hook", "claude", "PreToolUse", "gate"}, code: 7, handed: true},
		"the brief":                            {args: []string{"hook", "claude", "SessionStart"}, env: skeins, code: 7, handed: true},
		"the wake":                             {args: []string{"hook", "claude", "SessionStart", "wake"}, env: skeins, code: 7, handed: true},
		"a file's change":                      {args: []string{"hook", "claude", "FileChanged"}, env: skeins, code: 7, handed: true},
		"the wait at a stop, elevated":         {args: []string{"hook", "claude", "Stop", "wait"}, env: skeins, elevated: true, code: 7, handed: true},
		"the wait at a stop, no skein session": {args: []string{"hook", "claude", "Stop", "wait"}, code: 0},
		"elevated":                             {args: []string{"hook", "claude", "PreToolUse"}, env: skeins, elevated: true, code: 7, handed: true},
		"no hook line":                         {args: []string{"version"}, env: skeins, code: 7, handed: true},
		"a plain tool call":                    {args: []string{"hook", "claude", "PreToolUse"}, env: skeins, code: 2, asked: true},
		"the gate":                             {args: []string{"hook", "claude", "PreToolUse", "gate"}, env: skeins, code: 2, asked: true},
		"a stop":                               {args: []string{"hook", "claude", "Stop"}, env: skeins, code: 2, asked: true},
		"a contract of another skein, as ever": {args: []string{"hook", "claude", "PostToolUse"}, env: map[string]string{"SKEIN_FLEET": "acme", "SKEIN_AGENT": "hub", "SKEIN_CONTRACT": "1"}, code: 2, asked: true},
	} {
		e := &engine{answer: answer}
		s := serve(t, c.args, c.env, `{"session_id":"s1"}`, e, c.elevated)
		if s.code != c.code || (len(e.asks) == 1) != c.asked || s.handed != c.handed {
			t.Errorf("%s: exit %d, asked %d, handed %v; want %d, asked %v, handed %v", name, s.code, len(e.asks), s.handed, c.code, c.asked, c.handed)
		}
		if c.handed && (s.h != nil || s.in != `{"session_id":"s1"}`) {
			t.Errorf("%s: handed %+v with stdin %q, want no ask and the payload untouched", name, s.h, s.in)
		}
		if c.asked && (s.out != string(answer.Stdout) || s.err != string(answer.Stderr)) {
			t.Errorf("%s: wrote %q, %q, want the Engine's answer as it is", name, s.out, s.err)
		}
		if !c.asked && !c.handed && s.out+s.err != "" {
			t.Errorf("%s: said %q, want silence", name, s.out+s.err)
		}
	}
}

// What the small program asks is what skein's own hook asks: the hook
// line's words, the payload, who the session is, and a deadline inside the
// entry's budget.
//
// What it costs when this fails: the Engine answers for another agent,
// another config, or past the runtime's timeout.
func TestTheSmallProgramAsksAsSkeinsHookDoes(t *testing.T) {
	t.Parallel()
	e := &engine{}
	began := time.Now()
	serve(t, []string{"hook", "claude", "PreToolUse", "gate"}, skeins, `{"tool_name":"Bash"}`, e, false)
	if len(e.asks) != 1 {
		t.Fatalf("asked %d times", len(e.asks))
	}
	a := e.asks[0]
	c := a.Caller
	if a.Contract != spec.DoorVersion || a.Runtime != Runtime || a.Event != EvPreToolUse || a.Guard != "gate" || string(a.Payload) != `{"tool_name":"Bash"}` ||
		a.ID == "" || c.Project != "acme" || c.Agent != "builder-2" || c.Run != "r1" || c.Config != "3f2a" {
		t.Errorf("asked %+v", a)
	}
	limit := began.Add(time.Duration(TimeoutGuard)*time.Second - Margin)
	if a.By.IsZero() || a.By.After(limit) {
		t.Errorf("the ask gives up at %s, past the gate's budget at %s", a.By, limit)
	}
}

// An ask the Engine did not answer is handed to skein with the payload and
// why, and nothing is written by the small program itself; a payload that
// could not be read is handed on as unread, never asked.
//
// What it costs when this fails: an Engine that is down lets a tool call
// through, or skein's hook decides on a payload it never got.
func TestAnUnansweredAskIsHandedOnWithWhy(t *testing.T) {
	t.Parallel()
	down := &engine{err: spec.ErrEngineDown}
	s := serve(t, []string{"hook", "claude", "PreToolUse"}, skeins, `{"tool_name":"Read"}`, down, false)
	if !s.handed || s.h == nil || s.h.Cause != CauseDown || s.h.ID == "" || s.h.By.IsZero() || s.in != `{"tool_name":"Read"}` || s.out+s.err != "" {
		t.Errorf("an Engine that is down: handed %v, %+v, stdin %q, said %q", s.handed, s.h, s.in, s.out+s.err)
	}
	if !errors.Is(s.h.Err(), spec.ErrEngineDown) {
		t.Errorf("handed as %v, want down", s.h.Err())
	}

	var out bytes.Buffer
	var got *Handed
	asked := &engine{}
	code := Serve(t.Context(), []string{"hook", "claude", "PreToolUse"}, Ports{
		Getenv: func(k string) string { return skeins[k] }, In: failing{}, Out: &out, Err: &out,
		State:  func() (string, error) { return filepath.Abs("/state/skein") },
		Engine: func(string) spec.EngineHook { return asked },
		HandOff: func(_ io.Reader, h *Handed) int {
			got = h
			return 2
		},
		Now: time.Now,
	})
	if code != 2 || got == nil || got.Cause != CauseUnread || len(asked.asks) != 0 {
		t.Errorf("an unread payload: exit %d, handed %+v, asked %d", code, got, len(asked.asks))
	}
}

// failing is a stdin whose read fails.
type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, errors.New("read |0: broken pipe") }
