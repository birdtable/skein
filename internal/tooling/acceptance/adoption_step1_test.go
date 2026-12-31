//go:build cgo

package acceptance

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// netAdapters are the adapters whose calls cross the network: GitHub
// (forge), the operator channel (notify) and another machine (remote). A
// zero-config day calls none of them.
func netAdapters() map[string]string {
	return map[string]string{
		"forge":  "GitHub",
		"notify": "the operator channel",
		"remote": "another machine",
	}
}

// Adoption step one (a038, 2.2 step 1), through the binary: a developer
// runs init with the built-in default, no template, adds one agent of
// the kind init wrote, and runs up on the fake launcher. One agent
// starts. The ledger's lines are chained from Genesis, with no key to set
// up first. Nothing asks for a sign-in. Every outside call the edges
// recorded is local: no network adapter, and no target a network address
// (R1, R6).
//
// What it costs when this fails: the first ten minutes need a template,
// a key, a login or the network, and the person adopting skein stops
// there.
func TestAdoptionStep1(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "scout", "--kind", "builder"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	pushed(t, filepath.Join(agents, "scout"))
	var outs []string
	for _, args := range [][]string{{"fleet", "init"}, {"fleet", "start"}} {
		r := run(args...)
		outs = append(outs, r.Out())
		if r.Code != 0 {
			t.Fatalf("%s: exit %d:\n%s", strings.Join(args, " "), r.Code, r.Out())
		}
	}
	if !strings.Contains(outs[1], "1 started") {
		t.Fatalf("up started no agent:\n%s", outs[1])
	}
	for _, out := range outs {
		for _, w := range []string{"sign in", "sign-in", "log in"} {
			if strings.Contains(strings.ToLower(out), w) {
				t.Errorf("a zero-config run says %q:\n%s", w, out)
			}
		}
	}

	starts, faults := chained(t, enginetest.Ledger(t, env, "tidy"))
	for _, f := range faults {
		t.Error(f)
	}
	if starts != 1 {
		t.Errorf("the ledger holds %d start lines, want 1", starts)
	}

	edges := edgesKept(t, env)
	if len(edges["launcher"]) == 0 {
		t.Fatalf("no launcher edge, so this checked nothing: %v", edges)
	}
	for _, f := range offline(edges) {
		t.Error(f)
	}
}

// chained reads a ledger: how many lines start an agent, and each
// fault of its chain. A line not on schema 2, a first line not on Genesis, a
// line not on its predecessor's hash, or a hash that is not its own seal
// is a fault.
func chained(t *testing.T, ledgerText string) (starts int, faults []string) {
	t.Helper()
	sc := bufio.NewScanner(strings.NewReader(ledgerText))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	prev := ledger.Genesis
	n := 0
	for sc.Scan() {
		n++
		var l ledger.Line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			faults = append(faults, fmt.Sprintf("ledger line %d does not parse: %v", n, err))
			continue
		}
		if l.Action == "started" || l.Action == "resumed" {
			starts++
		}
		if l.Hash == "" || l.PrevHash != prev {
			faults = append(faults, fmt.Sprintf("ledger line %d is not chained: prev_hash %q, want %q, hash %q:\n%s", n, l.PrevHash, prev, l.Hash, sc.Text()))
		} else if s, err := ledger.Seal(l.PrevHash, l); err != nil || s.Hash != l.Hash {
			faults = append(faults, fmt.Sprintf("ledger line %d's hash is not its seal (%v):\n%s", n, err, sc.Text()))
		}
		prev = l.Hash
	}
	if n == 0 {
		faults = append(faults, "the ledger holds no line")
	}
	return starts, faults
}

// edgesKept stops env's Engine and its skein-database, and is the edge events
// the machine's database then holds, each "op target" by its adapter: the
// commands' own and the Engine's. No read of the Engine gives a call's target.
func edgesKept(t *testing.T, env map[string]string) map[string][]string {
	t.Helper()
	enginetest.Stop(t, env)
	enginetest.EndDatabase(t, stateOf(env)) // it holds the file while it runs
	db, err := store.OpenMachineWriter(t.Context(), paths.Dirs{State: stateOf(env)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	out := map[string][]string{}
	var after *spec.EventCursor
	for {
		page, more, err := db.EventPage(t.Context(), "", "", time.Time{}, time.Now(), after)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page {
			after = &spec.EventCursor{At: e.TS, ID: e.ID}
			if strings.HasPrefix(e.Kind, spec.EdgeKindPrefix) {
				out[e.Str("adapter")] = append(out[e.Str("adapter")], e.Str("op")+" "+e.Str("target"))
			}
		}
		if !more {
			return out
		}
	}
}

// labels are the local adapters whose target is a name in reverse-DNS
// form, not an address: the service adapter's is the launchd or systemd
// unit's label, such as dev.skein.view.
func labels() map[string]bool {
	return map[string]bool{"service": true}
}

// offline is each edge that reached past the machine: a call of a network
// adapter, or a target the recorder kept as a network address (a DNS name
// or an IP that is not loopback). A local target is a digest, a loopback
// address or a bare name such as a tmux session's.
func offline(edges map[string][]string) []string {
	var faults []string
	net, named := netAdapters(), labels()
	for adapter, calls := range edges {
		for _, c := range calls {
			op, target, _ := strings.Cut(c, " ")
			if what, ok := net[adapter]; ok {
				faults = append(faults, fmt.Sprintf("a zero-config run called %s (%s %s, target %q)", what, adapter, op, target))
				continue
			}
			if !named[adapter] && far(target) {
				faults = append(faults, fmt.Sprintf("a zero-config run reached %s: %s %s", target, adapter, op))
			}
		}
	}
	return faults
}

// far is whether target, as the recorder redacted it, is a network
// address off this machine.
func far(target string) bool {
	if target == "" || strings.HasPrefix(target, "sha256:") {
		return false
	}
	if a, err := netip.ParseAddr(target); err == nil {
		return !a.IsLoopback()
	}
	return strings.Contains(target, ".") && target != "localhost"
}
