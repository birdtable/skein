// Package hooknotice tells an agent's lead, once, when a hook of the
// agent's repo cannot run because a program it needs is not on the
// agent's PATH: one inbox note naming the agent, the repo, the hook and the
// program. A start is never refused for it (R9: it records and fails open).
//
// Once is kept in the ledger: each note sent is a ledger line of action
// Action, whose reason names the agent, the repo, the hook and the
// program, so a later start that finds that line sends nothing. No file of
// its own is kept.
package hooknotice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Action is the ledger action of a lead told of a hook that cannot run.
const Action = "hook-notice"

// From is who the note is from.
const From = "skein"

// A Fact is one hook of an agent's repo that cannot run for want of a
// program: the agent, the repo as the roster names it, the hook and the
// program.
type Fact struct {
	Agent, Repo, Hook, Need string
}

// Facts are the findings of agent's repo that are a missing program: a
// manager's shim whose program is not on the PATH, or a hook whose first
// line names one that is not. Other findings are the plan's and doctor's
// to say, not a note's.
func Facts(agent, repo string, finds []spec.HookFinding) []Fact {
	var out []Fact
	for _, f := range finds {
		if f.Kind != spec.HookNeedsProgram && f.Kind != spec.HookInterpreter {
			continue
		}
		fact := Fact{Agent: agent, Repo: repo, Hook: f.Hook, Need: f.Need}
		if !slices.Contains(out, fact) {
			out = append(out, fact)
		}
	}
	return out
}

// Reason is the ledger reason that keeps f told.
func (f Fact) Reason() string {
	return fmt.Sprintf("%s's %s hook needs %s", f.Repo, f.Hook, f.Need)
}

// Note is the note the lead is sent for f, at now.
func (f Fact) Note(now time.Time) spec.InboxNote {
	sum := sha256.Sum256([]byte(f.Agent + "\x00" + f.Reason()))
	return spec.InboxNote{
		ID: "hook-" + hex.EncodeToString(sum[:6]), At: now, From: From,
		Text: fmt.Sprintf("%s: %s's %s hook cannot run, since %s is not on its PATH, so the hook fails for want of it and not for the code. Install %s, or add its folder to the roster's env PATH. The start went ahead.", f.Agent, f.Repo, f.Hook, f.Need, f.Need),
	}
}

// told is whether lines, the project's ledger, already hold f told.
func told(lines []ledger.Line, project string, f Fact) bool {
	return slices.ContainsFunc(lines, func(l ledger.Line) bool {
		return l.Action == Action && l.Project == project && l.Agent == f.Agent && l.Reason == f.Reason()
	})
}

// Ports are where Tell sends a note, Post to Lead's inbox, and where it
// records one told, Record a ledger line.
type Ports struct {
	Lead   string
	Post   func(ctx context.Context, lead string, n spec.InboxNote) error
	Record func(ctx context.Context, l ledger.Line) error
}

// Tell sends p.Lead one note for each of facts that lines, the project's
// ledger as read, do not hold told, and appends the line that keeps it
// told, through p. A note whose post fails is not recorded,
// so a later start sends it; a note posted whose line could not be
// appended may be sent again, which is said in the error. It returns the
// notes sent and the first error, and never stops for one: the start goes
// on whatever it returns. A note and its line are one act of ctx's step, so
// neither is left without the other.
func Tell(ctx context.Context, project string, facts []Fact, lines []ledger.Line, now time.Time, p Ports) (sent []spec.InboxNote, err error) {
	keep := func(e error) {
		if err == nil {
			err = e
		}
	}
	for _, f := range facts {
		if told(lines, project, f) {
			continue
		}
		n := f.Note(now)
		l := ledger.Line{Schema: ledger.Schema, At: now, Project: project, Agent: f.Agent, Action: Action, By: From, Reason: f.Reason()}
		posted := false
		e := step.Act(ctx, func(ctx context.Context) error {
			if e := p.Post(ctx, p.Lead, n); e != nil {
				return fmt.Errorf("the note to %s on %s: %w", p.Lead, f.Agent, e)
			}
			posted = true
			if e := p.Record(ctx, l); e != nil {
				return fmt.Errorf("the note to %s on %s was sent, and its line in the history was not written, so a later start may send it again: %w", p.Lead, f.Agent, e)
			}
			return nil
		})
		if posted {
			sent = append(sent, n)
		}
		if e != nil {
			keep(e)
			continue
		}
		lines = append(lines, l)
	}
	return sent, err
}

// Run is Tell for a start of project's agents under d: the ledger read and
// appended under d, and each note posted to lead's inbox through the
// build's wired inbox. A ledger that cannot be read, or a build that wired
// no inbox, sends nothing and says why; the start goes on.
func Run(ctx context.Context, d paths.Dirs, project, lead string, facts []Fact, now time.Time) ([]spec.InboxNote, error) {
	if len(facts) == 0 {
		return nil, nil
	}
	lines, _, err := ledger.ReadPick(d, project, spec.LedgerPick{Actions: []string{Action}})
	if err != nil {
		return nil, fmt.Errorf("the history, read to send each hook notice once: %w", err)
	}
	in, err := spec.WiredInbox()
	if err != nil {
		return nil, err
	}
	return Tell(ctx, project, facts, lines, now, Ports{
		Lead: lead,
		Post: func(ctx context.Context, lead string, n spec.InboxNote) error {
			return in.Post(ctx, d.State, project, lead, n)
		},
		Record: func(ctx context.Context, l ledger.Line) error { return ledger.AppendDone(ctx, d, l) },
	})
}

// A Starting is one start, as Start reads it: the project, the agent, its
// repo (as the roster names it, or its folder), its lead, its folder, and
// the PATH its session will have, "" where the roster sets none, which the
// hook reader takes as skein's own, at Now.
// Starter is Start for each launched start s, under the state folder of d: the
// fleet's wiring hands it to the reconcile, which imports no notice.
func Starter(d paths.Dirs) func(context.Context, spec.HookStart) error {
	return func(ctx context.Context, s spec.HookStart) error {
		_, err := Start(ctx, d, Starting{Project: s.Project, Agent: s.Agent, Repo: s.Dir, Lead: s.Lead, Dir: s.Dir, Path: s.Path, Now: s.Now})
		return err
	}
}

type Starting struct {
	Project, Agent, Repo, Lead, Dir, Path string
	Now                                   time.Time
}

// Start is Run for one start, which plan's start calls once the session
// launched: s's agent's hooks in its folder read through
// the build's hook reader for a session on s.Path, and its lead told once
// of each missing program. A folder not there yet, or a build that wired no
// reader, has nothing to read and sends nothing; a read that fails sends
// nothing and says why. An agent with no lead, or the operator for one, has
// no inbox to tell, and sends nothing. The start goes on whatever it
// returns.
func Start(ctx context.Context, d paths.Dirs, s Starting) ([]spec.InboxNote, error) {
	if s.Lead == "" || s.Lead == roster.Operator {
		return nil, nil
	}
	r, err := spec.WiredHooks()
	if errors.Is(err, spec.ErrNotRegistered) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	finds, err := r.HookFindings(ctx, s.Dir, s.Path)
	if errors.Is(err, spec.ErrNoFolder) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("its repo's hooks, read to tell %s of a missing program: %w", s.Lead, err)
	}
	return Run(ctx, d, s.Project, s.Lead, Facts(s.Agent, s.Repo, finds), s.Now)
}
