package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// firstModel is an app that has read nothing, over acme, this folder's fleet,
// and tidy, whose warnings warn reads.
func firstModel(t *testing.T, warn WarnSource) (*Model, World) {
	t.Helper()
	w := World{Version: "v1", Engine: EngineUp, Fleets: []Fleet{{Name: "acme", Here: true, File: "acme.toml"}, {Name: "tidy", File: "tidy.toml"}, {Name: "gone", Why: "no file"}}}
	m := New(widgets.Look{Plain: true}).Naming("v1").OpenHere().Reading(t.Context(), func(context.Context, bool) World { return w }).Warning(warn)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	return m, w
}

// Before anything is read the app draws its frame and says what it reads; a
// reading that takes long is said with what to do, and the fleets take its
// place.
//
// What it costs when this fails: a person looks at a screen that says nothing
// and can't tell a slow Engine from a broken skein.
func TestTheFirstFrameSaysWhatItReads(t *testing.T) {
	t.Parallel()
	m, w := firstModel(t, nil)
	has(t, m.View(), "skein  v1", "reading your fleets…", "quit")
	if strings.Contains(m.View(), "longer than it should") || strings.Contains(m.View(), "Engine unread") {
		t.Errorf("the first frame says more than is known:\n%s", m.View())
	}
	m.Update(slowStartMsg{})
	has(t, strings.Join(strings.Fields(strings.ReplaceAll(m.View(), "│", "")), " "), "longer than it should", "press q and run skein doctor")
	m.Update(worldMsg{world: w})
	if m.Fleet() != "acme" || strings.Contains(m.View(), "longer than it should") {
		t.Errorf("the fleets read, the app is on %q:\n%s", m.Fleet(), m.View())
	}
	m.Update(slowStartMsg{})
	if m.slow {
		t.Error("a reading that came back is still called slow")
	}
}

// A person who went to another screen while the fleets were read stays there.
//
// What it costs when this fails: the screen changes under a person's keys.
func TestTheFirstWorldMovesNobody(t *testing.T) {
	t.Parallel()
	m, w := firstModel(t, nil)
	m.ReadingMac(func(context.Context) []MacRow { return nil })
	m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if m.Update(worldMsg{world: w}); m.Screen() != ScreenMac {
		t.Errorf("the first world moved a person from This computer to screen %d", m.Screen())
	}
}

// The settings warnings are read after the fleets are on the screen, a fleet
// at a time and never two readings at once; until a fleet's are read its
// overview says so, and a world read later keeps them.
//
// What it costs when this fails: the app waits for the slowest thing it reads,
// or says a fleet has no warnings that nobody looked for.
func TestTheWarningsAreReadAfterTheFleets(t *testing.T) {
	t.Parallel()
	var read []string
	m, w := firstModel(t, func(file string) SettingsRead {
		read = append(read, file)
		return SettingsRead{Warnings: []Warning{{Key: file + ": no such kind", At: file, Says: "no such kind"}}}
	})
	m.Update(worldMsg{world: w})
	has(t, m.View(), "acme.toml · reading its warnings…")
	if len(read) != 0 {
		t.Fatalf("the fleets waited for the warnings of %v", read)
	}
	if m.readWarnings() != nil {
		t.Error("a second reading of the warnings began while one was out")
	}
	for next := m.warnNext(m.world.Fleets[:2]); next != nil; {
		next = m.Update(next())
	}
	if !slices.Equal(read, []string{"acme.toml", "tidy.toml"}) || m.warning {
		t.Errorf("read the warnings of %v, still reading %v", read, m.warning)
	}
	has(t, m.View(), "acme.toml · 1 warning")
	m.Update(worldMsg{world: w, counts: true})
	has(t, m.View(), "acme.toml · 1 warning")
}
