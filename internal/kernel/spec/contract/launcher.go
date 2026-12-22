package contract

// The Launcher's suite: every launcher, the fake
// included, is held to one table over spec.Launcher and its roles, so a new
// launcher gets the whole table for one line in its own test. It has two
// variants. A launcher that runs reaches its runner or its Door on each
// start, resume and stop, and reads what skein did not start; one that runs
// nothing reaches neither and says the sessions skein did not start are
// unread, never an empty list.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A LauncherCase is a fresh launcher and what the suite starts on it.
type LauncherCase struct {
	Launcher       spec.Launcher
	Project, Agent string
	Command        spec.Command
	// Runs is the variant: a launcher that runs, or one that runs nothing.
	Runs bool
	// Reached is how many calls have reached the launcher's runner or its
	// Door so far: what it ran, or asked another machine to.
	Reached func() int
	// PlantOutside, where the case can, gives the launcher a session in
	// Project that skein did not start and returns its handle; nil where
	// the launcher cannot be given one.
	PlantOutside func() spec.Handle
	// Skip is the promises this case's stand-in cannot serve, by the first
	// word of the promise's name ("Send", "List"), each with why, said as
	// the promise is skipped.
	Skip map[string]string
}

// settled is the proof a close needs for agent: clean, pushed and stood down.
func settled(agent string) spec.Settled {
	zero := 0
	return spec.Settled{Agent: agent, Dirty: &zero, Unpushed: &zero, StoodDown: true}
}

// Launcher checks spec.Launcher against factory's cases.
func Launcher(t *testing.T, factory func(*testing.T) LauncherCase) {
	t.Helper()
	hold(t, skipping(factory), []promise[LauncherCase]{
		{"Start returns a handle with a key, of this launcher and agent", startKeyed},
		{"Resume is the handle again, or ErrNotSupported without native resume", resumeOrNotSupported},
		{"CloseSettled refuses an unsettled session and touches nothing", closeRefusesUnsettled},
		{"Send types where it can and is ErrNotSupported where it cannot", sendWhereItCan},
		{"Screen shows the pane and PressEnter presses, wherever Send types", screenWhereItTypes},
		{"List holds what it started, and not after a settled stop", listHoldsStarted},
		{"Open names no command for another launcher's handle, and runs nothing", openOthersNothing},
		{"Outside is read where it runs, unread where it runs nothing, and an outside session is left alone (R2)", outsideReadOrUnread},
		{"each start, resume and stop reaches the runner where it runs, and none does where it runs nothing", reachesTheRunner},
	})
}

// skipping is factory's case, with the test skipped where the case's Skip
// names the promise the test runs.
func skipping(factory func(*testing.T) LauncherCase) func(*testing.T) LauncherCase {
	return func(t *testing.T) LauncherCase {
		t.Helper()
		c := factory(t)
		name := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
		first, _, _ := strings.Cut(name, "_")
		if why, ok := c.Skip[first]; ok {
			t.Skip(why)
		}
		return c
	}
}

// start starts c's agent and fails the test where it cannot.
func start(t *testing.T, c LauncherCase) spec.Handle {
	t.Helper()
	h, err := c.Launcher.Start(t.Context(), c.Project, c.Agent, c.Command)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return h
}

// listed is whether c's launcher lists h for its project.
func listed(t *testing.T, c LauncherCase, h spec.Handle) bool {
	t.Helper()
	hs, err := c.Launcher.List(t.Context(), c.Project)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return slices.ContainsFunc(hs, func(x spec.Handle) bool { return x.Key == h.Key })
}

// startKeyed: a started session has a handle a later call can find.
func startKeyed(t *testing.T, c LauncherCase) {
	h := start(t, c)
	if h.Key == "" || h.Launcher != c.Launcher.Name() || h.Agent != c.Agent {
		t.Errorf("Start's handle %+v, want a key, launcher %s and agent %s", h, c.Launcher.Name(), c.Agent)
	}
}

// resumeOrNotSupported: a resume is native or refused, never a second start.
func resumeOrNotSupported(t *testing.T, c LauncherCase) {
	h := start(t, c)
	r, err := c.Launcher.Resume(t.Context(), h, c.Command)
	switch native := c.Launcher.Capabilities().NativeResume; {
	case !native && !errors.Is(err, spec.ErrNotSupported):
		t.Errorf("a resume without NativeResume: %v, want ErrNotSupported", err)
	case native && (err != nil || r.Key == ""):
		t.Errorf("a native resume: %+v, %v", r, err)
	}
}

// closeRefusesUnsettled: no close without the proof that the agent stood down.
func closeRefusesUnsettled(t *testing.T, c LauncherCase) {
	h := start(t, c)
	before := c.Reached()
	dirty := settled(c.Agent)
	dirty.StoodDown = false
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, dirty); !errors.Is(err, spec.ErrNotSettled) {
		t.Errorf("an unsettled close: %v, want ErrNotSettled", err)
	}
	if c.Reached() != before {
		t.Error("a refused close reached the runner")
	}
	if c.Runs && !listed(t, c, h) {
		t.Error("a refused close let the session go")
	}
}

// sendWhereItCan: Send keeps to Caps.Send.
func sendWhereItCan(t *testing.T, c LauncherCase) {
	h := start(t, c)
	err := c.Launcher.Send(t.Context(), h, "hello")
	if c.Launcher.Capabilities().Send != (err == nil) || (err != nil && !errors.Is(err, spec.ErrNotSupported)) {
		t.Errorf("Send with Caps.Send %v: %v", c.Launcher.Capabilities().Send, err)
	}
}

// screenWhereItTypes: a launcher that types into a session can also read
// what its pane shows and press Enter there, so a line that opens a dialog
// is never typed where nothing could see or answer it. One that types
// nothing presses nothing.
//
// What it costs when this fails: after an account switch, a relink on that
// launcher leaves each agent at Claude Code's dialog, taking every key, and
// a person has to answer it by hand.
func screenWhereItTypes(t *testing.T, c LauncherCase) {
	t.Helper()
	h := start(t, c)
	s, ok := spec.ScreenOf(c.Launcher)
	if !c.Launcher.Capabilities().Send {
		if ok {
			if err := s.PressEnter(t.Context(), h); !errors.Is(err, spec.ErrNotSupported) {
				t.Errorf("PressEnter without Caps.Send: %v, want ErrNotSupported", err)
			}
		}
		return
	}
	if !ok {
		t.Fatalf("%s types into a session and cannot read its pane or press Enter", c.Launcher.Name())
	}
	if err := c.Launcher.Send(t.Context(), h, "hello"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Screen(t.Context(), h); err != nil || !strings.Contains(got, "hello") {
		t.Errorf("Screen after hello was typed: %q, %v", got, err)
	}
	before := c.Reached()
	if err := s.PressEnter(t.Context(), h); err != nil {
		t.Errorf("PressEnter: %v", err)
	}
	if c.Runs && c.Reached() == before {
		t.Error("PressEnter reached no runner")
	}
}

// listHoldsStarted: List is what the launcher holds, by its label.
func listHoldsStarted(t *testing.T, c LauncherCase) {
	if !c.Runs {
		t.Skip("a launcher that runs nothing holds nothing to list")
	}
	h := start(t, c)
	if !listed(t, c, h) {
		t.Fatalf("List does not hold the started %s", h.Key)
	}
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, settled(c.Agent)); err != nil {
		t.Fatal(err)
	}
	if listed(t, c, h) {
		t.Errorf("List still holds %s after its stop", h.Key)
	}
}

// openOthersNothing: Open is a command, never a run, and only for its own handles.
func openOthersNothing(t *testing.T, c LauncherCase) {
	start(t, c)
	before := c.Reached()
	if cmd, ok := c.Launcher.Open(spec.Handle{Launcher: "other-" + c.Launcher.Name(), Agent: c.Agent, Key: "k", Version: spec.HandleVersion}); ok {
		t.Errorf("another launcher's handle opened as %v", cmd.Argv)
	}
	if c.Reached() != before {
		t.Error("Open reached the runner")
	}
}

// outsideReadOrUnread: what skein did not start is listed and left alone,
// or unread; what it started is never listed outside.
func outsideReadOrUnread(t *testing.T, c LauncherCase) {
	outs, err := c.Launcher.Outside(t.Context(), c.Project)
	switch {
	case !c.Runs && (!errors.Is(err, spec.ErrOutsideUnread) || outs != nil):
		t.Errorf("a launcher that runs nothing: %v, %v, want ErrOutsideUnread and no list", outs, err)
	case c.Runs && err != nil:
		t.Errorf("Outside: %v", err)
	}
	if c.Runs {
		mine := start(t, c)
		if outs, err := c.Launcher.Outside(t.Context(), c.Project); err == nil && slices.ContainsFunc(outs, func(o spec.Outside) bool { return o.Key == mine.Key }) {
			t.Errorf("a session skein started, %s, is listed outside: a stop would leave it, and R2 would never close it", mine.Key)
		}
	}
	if c.PlantOutside == nil {
		return
	}
	h := c.PlantOutside()
	if outs, err := c.Launcher.Outside(t.Context(), c.Project); err != nil || !slices.ContainsFunc(outs, func(o spec.Outside) bool { return o.Key == h.Key }) {
		t.Errorf("the planted session is not listed outside: %v, %v", outs, err)
	}
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, settled(h.Agent)); !errors.Is(err, spec.ErrOutside) {
		t.Errorf("a close of a session skein did not start: %v, want ErrOutside", err)
	}
}

// reachesTheRunner: the variant: a launcher that runs reaches its runner, one that runs nothing never does.
func reachesTheRunner(t *testing.T, c LauncherCase) {
	n := c.Reached()
	h := start(t, c)
	reached := func(what string) {
		t.Helper()
		m := c.Reached()
		if c.Runs && m <= n {
			t.Errorf("the %s did not reach the runner", what)
		}
		if !c.Runs && m != 0 {
			t.Errorf("the %s reached the runner of a launcher that runs nothing", what)
		}
		n = m
	}
	reached("start")
	if c.Launcher.Capabilities().NativeResume {
		if _, err := c.Launcher.Resume(t.Context(), h, c.Command); err != nil {
			t.Fatal(err)
		}
		reached("resume")
	}
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, settled(c.Agent)); err != nil {
		t.Fatal(err)
	}
	reached("stop")
}
