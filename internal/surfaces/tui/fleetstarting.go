package tui

// A fleet's start while it runs: the Engine, where the start brings it up too,
// then a row for each agent the start's plan names, as the fleet's own reading
// finds them.

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The marks of a step: done, under way, and to come.
const (
	markDone  = "✓"
	markDoing = "◐"
	markLater = "·"
)

// A following is what the app keeps of the fleet's start under way: the plan it
// was started from, whether the Engine was down then and when it was seen up, and
// when each agent was first seen to start, from when the start began.
type following struct {
	fleet     string
	plan      Soon
	engine    bool
	engineUp  time.Duration
	isUp      bool
	firstSeen map[string]time.Duration
}

// follow keeps up with the fleet's start under way, from the world as last read:
// nothing while there is none.
func (m *Model) follow() {
	if !m.engine.doing || m.engine.starts == "" {
		m.following = following{}
		return
	}
	if m.following.fleet != m.engine.starts {
		m.following = following{fleet: m.engine.starts, engine: m.world.Engine != EngineUp, firstSeen: map[string]time.Duration{}}
		if m.soon.ok && m.soon.fleet == m.engine.starts {
			m.following.plan = m.soon.soon
		}
	}
	ran := m.engine.ran.ran
	if m.following.engine && !m.following.isUp && m.world.Engine == EngineUp {
		m.following.isUp, m.following.engineUp = true, time.Since(m.engine.ran.began)
	}
	f, _ := m.world.find(m.following.fleet)
	for _, r := range f.Runs {
		if _, seen := m.following.firstSeen[r.Agent]; !seen {
			m.following.firstSeen[r.Agent] = ran
		}
	}
}

// follows is whether the overview on show is of the fleet being started, with a
// row to draw for who it starts.
func (m *Model) follows() bool {
	f, ok := m.world.find(m.fleet)
	return ok && m.screen == ScreenFleet && m.following.fleet == f.Name && len(m.startSteps(f)) > 0
}

// A startStep is one row of a start under way: who, how far it is, and what is
// said of it.
type startStep struct{ who, mark, says string }

// startSteps is a step for each agent of f's start, in the plan's order, and
// after them those that run and it does not name.
func (m *Model) startSteps(f Fleet) []startStep {
	var out []startStep
	plan := m.following.plan
	named := map[string]bool{}
	add := func(agent, waits string) {
		named[agent] = true
		out = append(out, m.startStep(f, agent, waits))
	}
	for _, a := range plan.Now {
		add(a, "waits its turn")
	}
	for _, b := range plan.Then {
		add(b.Agent, "waits for "+b.Lead+" to reach its prompt")
	}
	for _, r := range f.Runs {
		if !named[r.Agent] {
			add(r.Agent, "")
		}
	}
	return out
}

// startStep is how far agent of f is: up once it runs past its start, starting
// while the world says so, and until then what it waits for.
func (m *Model) startStep(f Fleet, agent, waits string) startStep {
	at := slices.IndexFunc(f.Runs, func(r AtWork) bool { return r.Agent == agent })
	if at < 0 {
		return startStep{agent, markLater, waits}
	}
	if f.Runs[at].State != wordStarting {
		return startStep{agent, markDone, "up"}
	}
	says := wordStarting
	if slices.Contains(m.following.plan.Resumes, agent) {
		says = "resuming its conversation"
	}
	if took := m.engine.ran.ran - m.following.firstSeen[agent]; took >= time.Second {
		says += ", " + strconv.Itoa(int(took/time.Second)) + " s"
	}
	return startStep{agent, markDoing, says}
}

// wordStarting is the state of an agent whose session is not at its prompt yet.
const wordStarting = "starting"

// engineStep is the Engine's own step, for a start that brings it up.
func (m *Model) engineStep() startStep {
	s := startStep{who: macEngine, mark: markDoing, says: wordStarting}
	if m.following.isUp {
		s.mark, s.says = markDone, fmt.Sprintf("up in %.1f s", m.following.engineUp.Seconds())
	}
	switch on := m.following.plan.AtLogin; {
	case on == nil:
	case *on:
		s.says += " · start at login: on"
	default:
		s.says += " · start at login: off (the default)"
	}
	return s
}

// followRows is the overview while its fleet starts.
func (m *Model) followRows(f Fleet) []widgets.PanelRow {
	steps := m.startSteps(f)
	if m.following.engine {
		steps = append([]startStep{m.engineStep()}, steps...)
	}
	width := 0
	for _, s := range steps {
		width = max(width, ansi.StringWidth(s.who))
	}
	rows := []widgets.PanelRow{{}, {Text: "Starting " + f.Name, Says: true}, {}}
	for _, s := range steps {
		rows = append(rows, widgets.PanelRow{Text: padTo(s.who, width) + "    " + s.mark + " " + s.says})
	}
	rows = append(rows, widgets.PanelRow{})
	if m.engine.failing {
		rows = append(rows, m.says(f.loopFailed(), false)...)
	}
	return append(rows, m.says("You can quit: the starts carry on in the Engine.", false)...)
}
