package claude

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// holding is the launchers in use, as the Mux answers Open: a
// handle of a launcher in held opens with that launcher's word and key,
// and asked records every handle it was asked for.
type holding struct {
	held  map[string]bool
	asked []spec.Handle
}

func (m *holding) Open(h spec.Handle) (spec.Command, bool) {
	m.asked = append(m.asked, h)
	if !m.held[h.Launcher] {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{h.Launcher, "open", h.Key}}, true
}

// The openers: a session the claude launcher holds, or one the list
// names a short id for, opens with claude attach in its own config home; a
// live session a launcher holds opens through that launcher, asked by its
// handle and named for it (tmux's and Superset's own lines are their
// adapters' TestOpen); nothing else opens. A launcher is never asked for a
// session that does not run, and one that names no command leaves it to
// claude attach.
//
// What it costs when this fails: open attaches in the default home, finds
// no session there, and a person thinks the agent is gone; or it prints a
// line for a session nobody can reach.
func TestEachSessionPicksItsOpener(t *testing.T) {
	r := Openers()
	if len(r) != 1 || r[0].Name() != "claude" {
		t.Fatalf("the runtime's openers: %v", r)
	}
	mux := &holding{held: map[string]bool{"superset": true, "tmux": true}}
	for _, tc := range []struct {
		t    spec.Target
		by   string
		line string
	}{
		{spec.Target{Project: "acme", Agent: "builder-2", ShortID: "a1b2", ConfigDir: "/h/work"}, "claude", "env CLAUDE_CONFIG_DIR=/h/work claude attach a1b2"},
		{spec.Target{Project: "acme", Agent: "hub", Handle: &spec.Handle{Launcher: "claude", Key: "c3d4"}}, "claude", "claude attach c3d4"},
		{spec.Target{Project: "acme", Agent: "hub", Live: true, Handle: &spec.Handle{Launcher: "claude", Key: "c3d4"}}, "claude", "claude attach c3d4"},
		{spec.Target{Project: "acme", Agent: "hub", Live: true, Handle: &spec.Handle{Launcher: "superset", Key: "w1"}}, "superset", "superset open w1"},
		{spec.Target{Project: "acme", Agent: "hub", Live: true, Handle: &spec.Handle{Launcher: "tmux", Key: "acme_hub"}}, "tmux", "tmux open acme_hub"},
	} {
		by, c, ok := spec.First(mux, r, tc.t)
		if !ok || by != tc.by || Line(c) != tc.line {
			t.Errorf("%+v: %s %q %v", tc.t, by, Line(c), ok)
		}
	}
	// A live session with no handle of a launcher's is not opened by a
	// name made up for it: a Superset workspace's id can't be. One that
	// does not run is never asked of its launcher.
	mux.asked = nil
	for _, none := range []spec.Target{{Agent: "hub"}, {Agent: "hub", Live: true}, {Agent: "hub", Handle: &spec.Handle{Launcher: "superset", Key: "w"}}} {
		if by, _, ok := spec.First(mux, r, none); ok {
			t.Errorf("%+v opened by %s", none, by)
		}
	}
	if len(mux.asked) != 0 {
		t.Errorf("a launcher was asked for a session that does not run: %+v", mux.asked)
	}
	live := spec.Target{Agent: "hub", Live: true, Handle: &spec.Handle{Launcher: "superset", Key: "w"}}
	if by, _, ok := spec.First(nil, r, live); ok {
		t.Errorf("no launcher in use, and %s opened it", by)
	}
	if by, _, ok := spec.First(&holding{}, r, live); ok {
		t.Errorf("its launcher names no command, and %s opened it", by)
	}
	if got := Line(Fleet("/acme/home", "")); got != "claude agents --cwd /acme/home" {
		t.Errorf("fleet: %s", got)
	}
	if got := Line(Fleet("/acme/home", "/h/w")); got != "env CLAUDE_CONFIG_DIR=/h/w claude agents --cwd /acme/home" {
		t.Errorf("fleet: %s", got)
	}
}
