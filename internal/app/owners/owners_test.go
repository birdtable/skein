package owners

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A machine of two projects: acme, whose builder-2 reports to hub, and
// shop, whose builder-a reports to lead-b, and a third registered whose
// roster does not read.
const (
	acmeRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
hub       = { kind = "lead", repo = "me/acme" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "me/acme" }
`
	shopRoster = `project = "shop"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
lead-b = { kind = "lead", repo = "me/shop" }
builder-a    = { kind = "builder", reports_to = "lead-b", repo = "me/shop" }
`
)

// machineOf registers acme, shop and broken in a state folder of the
// test's own, and is acme's roster as read.
func machineOf(t *testing.T) (paths.Dirs, map[string]string, *formation.Formation) {
	t.Helper()
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t), Data: isolate.TempDir(t)}
	files := map[string]string{}
	for name, body := range map[string]string{"acme": acmeRoster, "shop": shopRoster, "broken": "project = \n"} {
		file := filepath.Join(isolate.TempDir(t), "skein.toml") // past its links, as registry.Register holds it
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(d, name, file, time.Now()); err != nil {
			t.Fatal(err)
		}
		files[name] = file
	}
	f, err := rostertree.LoadRoster(d, files["acme"])
	if err != nil {
		t.Fatal(err)
	}
	return d, files, f
}

// An agent of any registered project reads with its lead, as
// project/lead or the operator, and the roster its name resolves in; what
// can't be read says why, never a lead (R5).
//
// What it costs when this fails: skein job names a holder by its project
// alone, and a waiter in another project asks the wrong lead to yield.
func TestAnAgentOfAnyProjectReadsWithItsLeadAndRoster(t *testing.T) {
	t.Parallel()
	d, files, _ := machineOf(t)
	b := New(d)
	for _, c := range []struct {
		project, agent string
		want           Owner
		unread         string
	}{
		{"shop", "builder-a", Owner{Project: "shop", Agent: "builder-a", Lead: "shop/lead-b", Roster: files["shop"]}, ""},
		{"acme", "builder-2", Owner{Project: "acme", Agent: "builder-2", Lead: "acme/hub", Roster: files["acme"]}, ""},
		{"shop", "lead-b", Owner{Project: "shop", Agent: "lead-b", Lead: formation.Operator, Roster: files["shop"]}, ""},
		{"shop", "builder-z", Owner{}, files["shop"] + " declares no agent called builder-z"},
		{"gone", "builder-a", Owner{}, "no fleet called gone is registered on this machine"},
		{"broken", "builder-a", Owner{}, files["broken"] + " does not load"},
		{"", "builder-a", Owner{}, "it names no fleet"},
	} {
		got := b.Of(c.project, c.agent)
		if c.unread == "" {
			if got != c.want || got.Line() != "lead "+c.want.Lead+", in "+c.want.Roster {
				t.Errorf("%s/%s: %+v, %q; want %+v", c.project, c.agent, got, got.Line(), c.want)
			}
			continue
		}
		if got.Lead != "" || !strings.HasPrefix(got.Unread, c.unread) || got.Line() != "lead unread: "+got.Unread {
			t.Errorf("%s/%s: %+v; want no lead and unread %q", c.project, c.agent, got, c.unread)
		}
	}
}

// Skein send refuses another project's agent, by project/agent or
// by a bare name another project declares, naming that agent's lead and
// the lead to ask instead: the caller's own, or the agent's for a person.
// A name no project declares, or one of its own project, is the roster's
// own refusal.
//
// What it costs when this fails: a send to another project's agent says
// only "no agent called builder-a", and the sender cannot tell whom to ask.
func TestASendToAnotherProjectNamesItsLeadAndYours(t *testing.T) {
	t.Parallel()
	d, files, acme := machineOf(t)
	for _, c := range []struct {
		name, caller string
		want         []string
	}{
		{"shop/builder-a", "builder-2", []string{"acme declares no agent called shop/builder-a", "shop/builder-a is shop's agent, whose lead is shop/lead-b (" + files["shop"] + ")", "scope rule's: send it from here with skein agent send --fleet shop builder-a \"<text>\" --apply"}},
		{"builder-a", "builder-2", []string{"acme declares no agent called builder-a", "shop/builder-a is shop's agent, whose lead is shop/lead-b", "skein agent send --fleet shop builder-a \"<text>\" --apply"}},
		{"shop/builder-a", formation.Operator, []string{"whose lead is shop/lead-b", "skein agent send --fleet shop builder-a"}},
		{"gone/builder-a", "builder-2", []string{"gone/builder-a is gone's agent, whose lead is unread: no fleet called gone is registered on this machine", "ask your own lead, hub"}},
		{"builder-z", "builder-2", nil},
		{"acme/builder-9", "builder-2", nil},
	} {
		got := New(d).Refusal(acme, c.name, c.caller)
		if c.name == "gone/builder-a" && strings.Contains(got, "skein agent send --fleet") {
			t.Errorf("%s: %q names a --project form for a project no one registered", c.name, got) // it would not deliver
		}
		if c.want == nil {
			if got != "" {
				t.Errorf("%s: %q, want the roster's own refusal", c.name, got)
			}
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s from %s: %q\nwant it to say %q", c.name, c.caller, got, w)
			}
		}
	}
}

// Skein job's line for each holder and waiter starts with its lead
// and roster, or why they are unread, and a person's shell, which no roster
// holds, has none; --json holds the same under "owners", by project/agent,
// and a listing with no agent in it gains no key.
//
// What it costs when this fails: skein job lists shop/builder-a with no lead,
// or a person's shell with a lead it does not have.
func TestEachHolderAndWaiterReadsWithItsLead(t *testing.T) {
	t.Parallel()
	d, files, _ := machineOf(t)
	b := New(d)
	builderA := spec.SlotHolder{Slot: 1, Project: "shop", Agent: "builder-a"}
	stranger := spec.SlotHolder{Slot: -1, Project: "gone", Agent: "builder-2"}
	person := spec.SlotHolder{Slot: -1, PID: 42}
	for h, want := range map[spec.SlotHolder]string{
		builderA: "lead shop/lead-b, in " + files["shop"] + "; ",
		stranger: "lead unread: no fleet called gone is registered on this machine; ",
		person:   "",
	} {
		if got := b.Note(h); got != want {
			t.Errorf("%s: %q, want %q", h.Who(), got, want)
		}
	}
	listed := b.Into(map[string]any{"schema": 1}, []spec.SlotHolder{builderA, stranger, person})
	own, _ := listed["owners"].(map[string]Owner)
	if len(own) != 2 || own["shop/builder-a"].Lead != "shop/lead-b" || own["gone/builder-2"].Unread == "" {
		t.Errorf("--json's owners: %+v", listed)
	}
	if _, ok := b.Into(map[string]any{}, []spec.SlotHolder{person})["owners"]; ok {
		t.Error("a listing of no agent gained owners")
	}
}
