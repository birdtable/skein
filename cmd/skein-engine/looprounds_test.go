package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// A fleet's last round is its own newest: another fleet's is not read for
// it, an older one told late does not take its place, and a fleet with none
// has none.
//
// What it costs when this fails: the Engine stops by itself while a start
// waits in a fleet, or never does, since a fleet's round is never read.
func TestAFleetsLastRoundIsItsOwnNewest(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	var l loopRounds
	if r, ok := l.of("acme"); ok {
		t.Errorf("before any round: %+v, want none", r)
	}
	l.ended("acme", spec.EngineRound{At: at, Why: "first", Waits: "hub waits to start"})
	l.ended("acme", spec.EngineRound{At: at.Add(time.Minute), Why: "second"})
	l.ended("acme", spec.EngineRound{At: at.Add(time.Second), Why: "left behind", Failed: "it was ended"})
	l.ended("tidy", spec.EngineRound{At: at.Add(time.Hour), Why: "tidy's"})
	for fleet, want := range map[string]string{"acme": "second", "tidy": "tidy's"} {
		if r, ok := l.of(fleet); !ok || r.Why != want {
			t.Errorf("%s's last round: %+v, %t; want %q", fleet, r, ok, want)
		}
	}
	if r, ok := l.of("other"); ok {
		t.Errorf("a fleet with no round: %+v, want none", r)
	}
}

// The program with the switch on stops by itself, with code 0, once its
// fleet's loop has made its round and nothing needs it: no agent, no session
// and no caller. Its loop calls its own door for as long as it runs, and is no
// caller whatever the program's file is named: this one's is "binary". What it
// leaves says why it stopped.
//
// What it costs when this fails: with the switch on, the Engine waits for
// ever for a first round that no loop tells it of, or takes its own loop for a
// command that is connected, and never stops by itself.
func TestTheEngineWithItsLoopsInsideStopsByItself(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	folders := foldersIn(t, placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_CONFIG_HOME": filepath.Join(home, "c")}))
	conf, err := machine.ConfigPath(folders)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, "skein.toml")
	for path, body := range map[string]string{
		conf: fmt.Sprintf("[engine]\nrest_after = %q\n", machine.MinRestAfter),
		file: noAgents(home),
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p, err := b.Env(loopsInsideEnv(t, home)...).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}

	r := p.Wait() // nobody asks it anything meanwhile, since a call is a reason to stay
	state := folders.State
	log, _ := os.ReadFile(filepath.Join(state, "acme", watchLog)) // none where no round was made
	if r.Code != 0 || ctx.Err() != nil {
		t.Fatalf("code %d (%v), want its own stop within a minute:\n%s\nacme's log:\n%s", r.Code, ctx.Err(), r.Out(), log)
	}
	if !strings.Contains(string(log), "plan acme") {
		t.Errorf("it stopped with no round of acme's loop made; its log:\n%s", log)
	}
	if s, ran, err := engineclient.TracesAt(state).LastStop(); !ran || err != nil || s.Reason != spec.EngineStopRested {
		t.Errorf("its last stop: %+v, %t, %v; want that it stopped by itself", s, ran, err)
	}
}
