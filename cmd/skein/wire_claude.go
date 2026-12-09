package main

// Claude's login, read by its presence, each reading recorded
//, and its capabilities beyond
// the runtime's port, which spec.Wired gives the commands by name.
// They are registered into a registry of their own first, so the session
// list goes to spec.Wired wrapped: every claude agents --json is recorded.

import (
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// loginLink is how the edges table lists the runtime's login read,
// Claude's: named here, where the adapter is wired, so app/edges names no
// runtime.
func loginLink() edges.Link {
	return edges.Link{
		Adapter:   "runtime/claude/login",
		Direction: "in, local file",
		Protocol:  "file read: whether a config home's .claude.json names an account, presence only",
		R9:        "closed for a start: an unread login blocks it as a missing one does (R5, R9)",
	}
}

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	login, err := edges.WrapLogin(claude.LoginAt, recorder, loginLink())
	if err != nil {
		panic(err)
	}
	cmd.ReadLogin = login
	hook.ReadEvent = claude.ReadEvent
	hook.Encode, hook.EncodeDeny = claude.Encode, claude.EncodeDeny
	spec.RegisterSessionFiles(claude.SessionFiles{})
	var own spec.Launchers
	d, _ := readDirs() //nolint:errcheck // a home not read is a Claude with no default home, which says so where it is asked for one
	if err := claude.Register(&own, d.Home); err != nil {
		panic(err)
	}
	if err := spec.Wired.AddRuntime(claudeName, wrapCaps(&own, claudeName)); err != nil {
		panic(err)
	}
	// A start's version probe calls claude --version: linked here, at init,
	// so doctor --edges reads its detects as linked, and recorded (#4413).
	if _, err := edges.WrapRuntime(recorder, spec.Wired.Runtime(claudeName).Maker.Make(nil, nil, nil)); err != nil {
		panic(err)
	}
	lifecycle.WrapProbe = wrapProbe
}

// wrapProbe is the runtime a start's version probe calls, its detect
// recorded through the edges' recorder. init has taken its link, so the
// wrap cannot fail; were it to, the runtime is called as made.
func wrapProbe(rt spec.Runtime) spec.Runtime {
	w, err := edges.WrapRuntime(recorder, rt)
	if err != nil {
		return rt
	}
	return w
}

// claudeName is the runtime's name, skein.toml's runtime = "claude".
const claudeName = "claude"

// wrapCaps are the capabilities own holds for name, the session list
// wrapped and the rest as they are.
func wrapCaps(own *spec.Launchers, name string) spec.RuntimeCaps {
	var c spec.RuntimeCaps
	c.Settings, _ = own.RuntimeSettings(name)
	c.MCP, _ = own.RuntimeMCP(name)
	c.Env, _ = own.RuntimeEnv(name)
	c.StandDown, _ = own.RuntimeStandDown(name)
	if f, err := own.RuntimeFloor(name); err == nil {
		c.Floor = f
	}
	c.Homes, _ = own.RuntimeHomes(name)
	c.Trust, _ = own.RuntimeTrust(name)
	c.Open, _ = own.RuntimeOpen(name)
	made := own.Runtime(name)
	c.Maker, c.Doctor, c.Plugin, c.StartContext = made.Maker, made.Doctor, made.Plugin, made.StartContext
	if l, err := own.RuntimeSessions(name); err == nil {
		w, err := edges.WrapSessionLister(recorder, name, l)
		if err != nil {
			panic(err)
		}
		c.Sessions = w
	}
	return c
}
