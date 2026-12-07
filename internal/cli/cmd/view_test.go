package cmd

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/view"
)

// The view serves every registered project and the one the command found,
// which the registry may not hold yet: shown as unregistered, never
// dropped, and never twice.
//
// What it costs when this fails: the view drops the project it was started in, or lists it twice.
func TestTheViewServesTheRegistryAndTheProjectItFound(t *testing.T) {
	registerAcme(t)
	acme, _ := filepath.Abs("../../formation/testdata/acme.toml")
	tidy, _ := filepath.Abs("../../formation/testdata/tidy.toml")
	ps, err := registry.Scope{Name: "acme", File: acme}.Served(envDirs(t))
	if err != nil || len(ps) != 1 || ps[0].Status != registry.OK {
		t.Errorf("a registered project found: %+v %v", ps, err)
	}
	ps, err = registry.Scope{Name: "tidy", File: tidy}.Served(envDirs(t))
	if err != nil || len(ps) != 2 || ps[1].Status != registry.Unregistered || ps[1].Formation == nil {
		t.Errorf("a project not registered: %+v %v", ps, err)
	}
	ps, _ = registry.Scope{Name: "acme", File: tidy}.Served(envDirs(t))
	if len(ps) != 1 || ps[0].File != tidy {
		t.Errorf("a registered name found at another file: %+v", ps)
	}
	if ps, _ = (registry.Scope{How: registry.ByAll}).Served(envDirs(t)); len(ps) != 1 {
		t.Errorf("every project: %+v", ps)
	}
}

// A state folder left from a trial, with a spool and no entry in
// projects.toml, is no project: the home lists the registry only.
//
// What it costs when this fails: a project nobody registered shows on the
// home, as "acme" did from the live trials.
func TestTheViewServesNoStateFolderTheRegistryLacks(t *testing.T) {
	registerAcme(t)
	loose := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", "loose", "events")
	if err := os.MkdirAll(loose, 0o700); err != nil {
		t.Fatal(err)
	}
	ps, err := registry.Scope{How: registry.ByAll}.Served(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Name == "loose" {
			t.Errorf("a state folder is served as a project: %+v", p)
		}
	}
}

// view serves nothing: a port that answers as skein is Skein Web, said
// with its page; one that answers as something else is held; one that
// refuses has no Engine serving there, refused, naming the Engine's start.
//
// What it costs when this fails: view serves the page itself beside the
// Engine, or treats another program's answer as Skein Web, or says nothing
// of how to have the page served.
func TestTheProbeTellsSkeinFromAnythingElse(t *testing.T) {
	skein := func(string) (api.Health, error) { return api.Health{Name: "skein"}, nil }
	out, code := capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{All: true, Addr: "127.0.0.1:7420", Probe: skein})
	})
	if code != 0 {
		t.Errorf("exit %d", code)
	}
	says(t, "Skein Web there", out, "Skein Web answers on http://127.0.0.1:7420/", "served by the Engine")
	other := func(string) (api.Health, error) { return api.Health{}, view.ErrOther }
	out, code = capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{All: true, Addr: "127.0.0.1:7420", Probe: other})
	})
	if code != ending.Code(ending.Usage) {
		t.Errorf("exit %d", code)
	}
	says(t, "something else", out, "something else holds 127.0.0.1:7420", "machine.toml's view_addr")
	none := func(string) (api.Health, error) { return api.Health{}, errors.New("connection refused") }
	out, code = capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{All: true, Addr: "127.0.0.1:7420", Probe: none})
	})
	if code != ending.Code(ending.NotReady) || strings.Contains(out, "serving the view") {
		t.Errorf("nothing there: exit %d", code)
	}
	says(t, "nothing there", out, "nothing answers on 127.0.0.1:7420", "skein engine start", "web.log")
	if view.Refused(view.ErrOther) || !view.Refused(&net.OpError{Op: "dial", Err: errors.New("connection refused")}) || view.Refused(nil) {
		t.Error("refused")
	}
	out, code = capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{Project: "shop", Addr: "127.0.0.1:7420", Probe: other})
	})
	if code != ending.Code(ending.Usage) {
		t.Errorf("an unknown project: exit %d", code)
	}
	says(t, "an unknown project", out, "not a registered project")
}

// --agent opens the agent's route for an agent the project declares, and is
// refused for one it doesn't, with the near name, and with no project.
// --project on start and stop finds the file through the registry.
//
// What it costs when this fails: an open link lands on a 404, or the
// view's start and stop run against the wrong folder.
func TestTheViewOpensOnAnAgentAndStartFindsItsProject(t *testing.T) {
	registerAcme(t)
	skein := func(string) (api.Health, error) { return api.Health{Name: "skein"}, nil }
	out, code := capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{Project: "acme", Agent: "builder-2", Addr: "127.0.0.1:7420", Probe: skein})
	})
	if code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
	says(t, "an agent", out, "http://127.0.0.1:7420/p/acme/agents/builder-2")
	out, code = capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{Project: "acme", Agent: "builder-3", Addr: "127.0.0.1:7420", Probe: skein})
	})
	if code != ending.Code(ending.Usage) {
		t.Errorf("an unknown agent: exit %d", code)
	}
	says(t, "an unknown agent", out, "Did you mean builder-2?")
	if _, code := capture(t, func() int {
		return View(t.Context(), envDirs(t), ViewOptions{All: true, Agent: "builder-2", Addr: "127.0.0.1:7420", Probe: skein})
	}); code != ending.Code(ending.Usage) {
		t.Errorf("--agent with no project: exit %d", code)
	}

	acme, _ := filepath.Abs("../../formation/testdata/acme.toml")
	if f, code := ProjectFile(envDirs(t), "acme", "skein.toml"); code != 0 || f != acme {
		t.Errorf("--project acme: %q, exit %d", f, code)
	}
	if f, code := ProjectFile(envDirs(t), "", "x.toml"); code != 0 || f != "x.toml" {
		t.Errorf("no --project is --file: %q, exit %d", f, code)
	}
	if _, code := capture(t, func() int { _, c := ProjectFile(envDirs(t), "shop", ""); return c }); code != ending.Code(ending.Usage) {
		t.Errorf("an unknown --project: exit %d", code)
	}
}

// With no --addr the view takes machine.toml's view_addr, then the default,
// and --addr beats both.
//
// What it costs when this fails: a machine that moved the view off 7420
// because something else holds it gets "something else holds 127.0.0.1:7420"
// from every skein view.
func TestTheViewTakesMachineTomlsAddress(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	var asked []string
	at := func(addr string) ViewOptions {
		return ViewOptions{All: true, Addr: addr, Probe: func(addr string) (api.Health, error) {
			asked = append(asked, addr)
			return api.Health{Name: "skein"}, nil
		}}
	}
	if _, code := capture(t, func() int { return View(t.Context(), envDirs(t), at("")) }); code != 0 || asked[len(asked)-1] != "127.0.0.1:7420" {
		t.Errorf("no machine.toml: exit %d, asked %v", code, asked)
	}
	_ = os.MkdirAll(filepath.Join(cfg, "skein"), 0o700)
	_ = os.WriteFile(filepath.Join(cfg, "skein", "machine.toml"), []byte("view_addr = \"127.0.0.1:7499\"\n"), 0o600)
	out, code := capture(t, func() int { return View(t.Context(), envDirs(t), at("")) })
	if code != 0 || asked[len(asked)-1] != "127.0.0.1:7499" || !strings.Contains(out, "http://127.0.0.1:7499/") {
		t.Errorf("view_addr: exit %d, asked %v\n%s", code, asked, out)
	}
	if _, code := capture(t, func() int { return View(t.Context(), envDirs(t), at("127.0.0.1:7421")) }); code != 0 || asked[len(asked)-1] != "127.0.0.1:7421" {
		t.Errorf("--addr: exit %d, asked %v", code, asked)
	}
}

// asks is a prober that answers as skein for its first held asks, and
// refuses after, closing at once its nth ask is made.
func asks(held, n int) (view.Prober, <-chan struct{}) {
	var count atomic.Int32
	var once sync.Once
	at := make(chan struct{})
	return func(string) (api.Health, error) {
		c := int(count.Add(1))
		if c >= n {
			once.Do(func() { close(at) })
		}
		if c <= held {
			return api.Health{Name: "skein"}, nil
		}
		return api.Health{}, errors.New("connection refused") // nothing listens
	}, at
}

// engine web, under the Engine, waits while a view answers on its address,
// saying so once, and serves once the address is free; an Engine's stop
// while it waits ends it 0. It never ends to be started again.
//
// What it costs when this fails: the Engine starts Skein Web every 10 s
// beside a view a person runs, two log lines each time, or never takes the
// address once that view stops.
func TestEngineWebWaitsForTheAddressQuietly(t *testing.T) { //nolint:paralleltest // serial: capture swaps the process's stdout and stderr
	for _, c := range []struct {
		name       string
		held, stop int // asks answered, and the ask at which the Engine stops
		serves     bool
	}{
		{"a held address, then the Engine's stop", 1 << 20, 4, false},
		{"a held address that frees", 2, 3, true}, // the wait's three asks, the third free
	} {
		probe, at := asks(c.held, c.stop)
		ctx, cancel := context.WithCancel(t.Context())
		go func() { <-at; cancel() }()
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		_ = l.Close()
		out, code := capture(t, func() int {
			return EngineWeb(ctx, envDirs(t), ViewOptions{Addr: addr, All: true, Probe: probe}, time.Millisecond)
		})
		cancel()
		if code != 0 || strings.Count(out, "answers already") != 1 || strings.Contains(out, "serving the view on http://"+addr) != c.serves {
			t.Errorf("%s: exit %d, said:\n%s", c.name, code, out)
		}
	}
}
