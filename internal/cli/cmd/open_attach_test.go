package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/ask"
)

// attaching is a launcher that takes a person in: back is how they leave, and
// went each session they were taken to.
type attaching struct {
	spec.Launcher
	back string
	fail error
	went []string
}

func (a *attaching) Back(context.Context, spec.Handle) string { return a.back }

func (a *attaching) Attach(_ context.Context, h spec.Handle, _ spec.Terminal) error {
	a.went = append(a.went, h.Key)
	return a.fail
}

// A person at a terminal is taken into the agent's session by the launcher
// that holds it, told first how they come back. With --no-input, under
// --dry-run, in an agent's session or with nobody at a terminal, the line is
// printed and nothing runs, and so it is where the launcher can't take them,
// which is said.
//
// What it costs when this fails: a script or an agent hangs inside another
// agent's terminal, or a person goes in with no way out they know of.
func TestAttachTakesAPersonInAndPrintsTheLineToAnyoneElse(t *testing.T) {
	for _, c := range []struct {
		name, back, agent string
		fail              error
		noInput, alone    bool // --no-input, and no terminal
		dry               bool // --dry-run
		can               bool // the launcher takes a person in
		went              bool
		code              string
		says              []string
	}{
		{name: "a person", back: "ctrl+b, then d", can: true, went: true, says: []string{"builder runs in fake. ctrl+b, then d brings you back, and leaves it running."}},
		{name: "a window of its own", can: true, went: true, says: []string{"builder is open in fake's own window."}},
		{name: "it fails", back: "ctrl+b, then d", can: true, went: true, fail: errors.New("no server"), code: ending.Failed, says: []string{"did not take you to builder: no server", "fake open "}},
		{name: "--no-input", can: true, noInput: true, says: []string{"open builder through fake, in your terminal:", "fake open "}},
		{name: "--dry-run", can: true, dry: true, says: []string{"open builder through fake, in your terminal:", "fake open "}},
		{name: "an agent", can: true, agent: "hub", says: []string{"open builder through fake, in your terminal:", "fake open "}},
		{name: "no terminal", can: true, alone: true, says: []string{"open builder through fake, in your terminal:", "fake open "}},
		{name: "a launcher that can't", says: []string{"skein can't take you there itself, so open builder through fake, in your terminal:", "fake open "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, fmt.Sprintf(twoAgents, 2))
			p.worktree(t, "builder")
			p.session(t, map[string]string{"builder": "idle"})
			h, err := p.fake.Start(t.Context(), "acme", "builder", spec.Command{Argv: []string{"claude"}})
			if err != nil {
				t.Fatal(err)
			}
			l := &attaching{Launcher: p.fake, back: c.back, fail: c.fail}
			if c.can {
				swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return l, nil })
			}
			posixShell(t)
			was := ui.Run
			t.Cleanup(func() { ui.Run = was })
			ui.Run.NoInput, ui.Run.DryRun = c.noInput, c.dry
			t.Setenv("SKEIN_AGENT", c.agent)
			var out string
			var code int
			run := func() int { return Open(t.Context(), OpenOptions{File: p.file, Agent: "builder"}) }
			if c.alone {
				out, code = capture(t, run)
			} else {
				person := &ask.Person{}
				atTerminal(t, person)
				code = run()
				out = person.Said()
			}
			if want := map[bool]int{true: 0, false: ending.Code(c.code)}[c.code == ""]; code != want {
				t.Errorf("exit %d, want %d", code, want)
			}
			says(t, c.name, strings.Join(strings.Fields(out), " "), c.says...)
			if c.went != (len(l.went) == 1 && l.went[0] == h.Key) {
				t.Errorf("taken to %v, want taken: %v", l.went, c.went)
			}
		})
	}
}
