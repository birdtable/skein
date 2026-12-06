package hooks

// The ask guard's reads (7.2, R9): the roster and the phase, handed to
// guard.Ask, which decides. An unreadable phase or roster refuses.

import (
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/domain/guard"
	dphase "github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/phase"
)

// Ask is the ask guard's answer to in. A deny or a held question is
// recorded.
func Ask(in spec.Event, perr error, d Deps) spec.Reply {
	return askVerdict(in, perr, d).answer(GuardAsk, in, d)
}

// askVerdict is the ask guard: it reads the roster and the phase and
// hands them to guard.Ask, which decides.
func askVerdict(in spec.Event, perr error, d Deps) verdict {
	a := guard.AskInput{Tool: in.Tool, Payload: perr, Agent: d.Env.Agent, Words: brief.Unattended}
	if perr == nil && in.Tool == guard.AskTool {
		if p, err := d.Load(d.Env.Project); err != nil {
			a.Roster = err
		} else {
			f := p.Tree.Formation
			if ag, ok := f.Agent(d.Env.Agent); ok {
				a.Kind = ag.Role
			}
			r := d.readPhase(f)
			a.Configured, a.StateErr, a.State = r.Configured, r.Err, askState(r)
		}
	}
	return verdictOf(guard.Ask(a))
}

// askState is r as the ask guard reads the state: today's [phases.<name>]
// reading, which always has its rules, so Known (reading
// [states.<name>] is the wiring's row).
func askState(r phase.Reading) dphase.State {
	return dphase.State{Known: true, Name: r.File.Phase, Decision: r.File.Decision, Unattended: r.Rules.Unattended, Ask: r.Rules.Ask, Repos: r.Rules.Repos}
}
