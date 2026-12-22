package spec

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
)

// Runtime gives a call site every capability with no lookup of its own: the
// registered ones as they are, "" the one registered, and each missing one a
// stand-in that fails where it is called, in RuntimeSettings' words (#844).
// The session list's stand-in names every home unread and unlisted, so
// nothing starts on it.
//
// What it costs when this fails: a build without the runtime calls a nil
// capability and panics, or lists no session and starts what already runs.
func TestARuntimesCapabilitiesStandInByNameWhereNoneIsWired(t *testing.T) {
	l, f := new(Launchers), fakeRuntime{}
	if err := l.AddRuntime("fake", RuntimeCaps{Settings: f, Env: f}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fake", ""} {
		c := l.Runtime(name)
		if b, err := c.Settings.SettingsFile(SettingsSpec{}); err != nil || string(b) != "fake" || c.Env.Program() != "fake" {
			t.Errorf("%q: the registered settings and setup are not the fake's: %q %v", name, b, err)
		}
		if _, err := c.MCP.MCPFile(nil, nil); !errors.Is(err, ErrNotRegistered) || err.Error() != `the runtime "fake"'s MCP definitions: not registered` {
			t.Errorf("%q: MCP nobody registered: %v", name, err)
		}
		got := c.Sessions.List(context.Background(), nil, []Home{{Label: "work"}})
		want := `work: the runtime "fake"'s session list: not registered`
		if len(got.Reads) != 0 || len(got.NoList) != 1 || got.NoList[0] != want || len(got.Unread) != 1 || got.Unread[0] != want {
			t.Errorf("%q: a session list nobody registered: %+v", name, got)
		}
	}
	c := l.Runtime("nobody")
	if _, err := c.Settings.SettingsFile(SettingsSpec{}); !errors.Is(err, ErrNotRegistered) || err.Error() != `the runtime "nobody"'s settings: not registered` ||
		c.Env.Program() != "" || c.Env.EnvSettings() != nil {
		t.Errorf("a runtime nobody registered: %v, %q", err, c.Env.Program())
	}
	if w, b := c.StandDown.StandDownWords(), c.StandDown.StandDownBlock(); w != "" || b.StopBlock != "" {
		t.Errorf("a stand-down nobody registered words: %q, %+v", w, b)
	}
	if err := l.AddRuntime("other", RuntimeCaps{}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Runtime("").Settings.SettingsFile(SettingsSpec{}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("no name among two: %v", err)
	}
	if got := l.Runtime("").Sessions.List(context.Background(), nil, nil); len(got.NoList) != 1 || len(got.Unread) != 1 {
		t.Errorf("no name among two, no home: %+v", got)
	}
}

// The stand-ins of the homes, their trust and the openers (#862): a home read
// fails by name, each home is unread, no id is taken, and trust and the
// openers say nothing, so doctor and status name the fault once, at the homes.
//
// What it costs when this fails: a build without the runtime panics on a nil
// capability in status, or finds no transcript and says the session has none.
func TestAHomeCapabilityStandsInByNameWhereNoneIsWired(t *testing.T) {
	c := new(Launchers).Runtime("nobody")
	if _, err := c.Homes.EnvHome(environ.Env{}, "/home/someone"); !errors.Is(err, ErrNotRegistered) || err.Error() != `the runtime "nobody"'s config homes: not registered` {
		t.Errorf("EnvHome: %v", err)
	}
	if homes, unread := c.Homes.HomesOf([]ConfigHome{{Label: "work"}}); homes != nil || len(unread) != 1 || unread[0] != `work: the runtime "nobody"'s config homes: not registered` {
		t.Errorf("HomesOf: %v %v", homes, unread)
	}
	if found, unread := c.Homes.Find(nil, "x"); found != nil || len(unread) != 1 || c.Homes.IsSessionID("x") {
		t.Errorf("Find: %v %v", found, unread)
	}
	ctx := context.Background()
	if c.Trust.Untrusted(ctx, nil, nil, "d")+c.Trust.UntrustedIn(ctx, nil, nil, "l", "d")+c.Trust.UnacceptedNote(ctx, nil, "l", "m")+c.Open.Line(Command{}) != "" || c.Open.Openers() != nil {
		t.Error("trust and the openers say nothing without a runtime")
	}
}
