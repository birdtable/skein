package hooks

// The ask guard's reads (7.2, R9): the roster and the phase, handed to
// guard.Ask, which decides. An unreadable phase or roster refuses. A
// question the guard records is written here, as a guard.decision line the
// notice round tells its lead and the record from, and one that cannot be
// written is let through to wait for a person.

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/domain/guard"
	dphase "github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/phase"
)

// The words and data of a recorded question's line: its decision, record,
// and the question's own text, redacted and clipped to QuestionLen.
const (
	decideRecord = spec.GuardRecord
	keyQuestion  = spec.KeyQuestion
	QuestionLen  = 600
)

// Ask is the ask guard's answer to in. A deny or a held question is
// recorded; a question the guard records is written first, and where that
// fails it is let through, so it waits for a person and is never lost.
func Ask(in spec.Event, perr error, d Deps) spec.Reply {
	v, record := askVerdict(in, perr, d)
	if !record {
		return v.answer(GuardAsk, in, d)
	}
	data := map[string]any{keyGuard: GuardAsk, keyDecision: decideRecord, keyReason: v.reason, keyTool: in.Tool,
		spec.KeyUseID: in.ToolUse, keyQuestion: questionOf(in.Raw), "phase": v.phase}
	if err := recordQuestion(in, data, d); err != nil {
		v = verdict{held: true, phase: v.phase, reason: "the question could not be recorded, so it waits for a person: " + err.Error()}
		return v.answer(GuardAsk, in, d)
	}
	return spec.Reply{Deny: v.reason}
}

// askVerdict is the ask guard: it reads the roster and the phase and
// hands them to guard.Ask, which decides; record is a question it records.
func askVerdict(in spec.Event, perr error, d Deps) (verdict, bool) {
	a := guard.AskInput{Tool: in.Tool, Payload: perr, Agent: d.Env.Agent, Words: brief.Unattended, Recorded: brief.Recorded}
	if perr == nil && in.Tool == guard.AskTool {
		if p, err := d.Load(d.Env.Project); err != nil {
			a.Roster = err
		} else {
			f := p.Tree.Formation
			own := ""
			if ag, ok := f.Agent(d.Env.Agent); ok {
				a.Kind, a.NoLead = ag.Role, noLead(ag)
			}
			if e, err := p.Tree.Resolve(d.Env.Agent); err == nil {
				own = e.AskMode
			}
			r := d.readPhase(f)
			a.Configured, a.StateErr, a.State = r.Configured, r.Err, askState(r)
			a.Block = formation.AskModeOf(r.Rules.AskMode, own) == formation.AskBlock
		}
	}
	dec := guard.Ask(a)
	v := verdictOf(dec)
	v.phase = a.State.Name
	return v, dec.Record
}

// askState is r as the ask guard reads the state: its [states.<name>],
// which the formation folds into the phase's rules, so Known.
func askState(r phase.Reading) dphase.State {
	return dphase.State{Known: true, Name: r.File.Phase, Decision: r.File.Decision, Unattended: r.Rules.Unattended, Ask: r.Rules.Ask, Repos: r.Rules.Repos}
}

// errNoRecord is a hook with no record wired: a question it would record
// is kept nowhere, so it is let through.
var errNoRecord = errors.New("no record is wired to keep it")

// recordQuestion writes a recorded question's line, and says why it could
// not: a hook with no record keeps nothing.
func recordQuestion(in spec.Event, data map[string]any, d Deps) error {
	if d.Record == nil {
		return errNoRecord
	}
	return RecordKind(d.ctx(), in, event.GuardDecision, data, d)
}

// questionOf is the question an AskUserQuestion payload asks, each of its
// questions on one line, redacted and clipped: "" where raw holds none.
func questionOf(raw []byte) string {
	var p struct {
		Input struct {
			Questions []struct {
				Question string `json:"question"`
			} `json:"questions"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return ""
	}
	var qs []string
	for _, q := range p.Input.Questions {
		if t := strings.Join(strings.Fields(q.Question), " "); t != "" {
			qs = append(qs, t)
		}
	}
	return Clip(redact.Shapes().String(strings.Join(qs, " / ")), QuestionLen)
}
