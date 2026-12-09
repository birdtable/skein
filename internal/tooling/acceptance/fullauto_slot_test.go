package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fullAutoSlot is the heavy-slot part of the full-auto case: a builder's heavy-test run that
// uses no CPU time past machine.toml's stall_after is listed stalled by skein job, and the
// fleet's round in the Engine names it to the builder's lead, through the lead's inbox, so no
// person waits on a slot a quiet run holds.
func fullAutoSlot(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	body := strings.Replace(readFile(roster), `builder = { kind = "builder", repo = "me/tidy" }`,
		`lead    = { kind = "builder", repo = "me/tidy" }`+"\n"+`builder = { kind = "builder", reports_to = "lead", repo = "me/tidy" }`, 1)
	body = strings.Replace(body, "cap      = 1", "cap      = 3", 1) + "\n[sweep]\nevery = \"10s\"\n"
	if err := os.WriteFile(roster, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	slot := "\n[jobs.heavy-test]\nslots = 1\nstall_after = \"1s\"\n"
	if err := os.WriteFile(mt, []byte(readFile(mt)+slot), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := machine.ParseConfig(mt, []byte(readFile(mt)))
	if err != nil {
		t.Fatal(err)
	}
	after := m.Jobs["heavy-test"].Stall()
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	pushed(t, filepath.Join(agents, "lead"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}

	// builder's run holds the slot and sleeps: a tree that uses no CPU time
	ready := filepath.Join(isolate.TempDir(t), "ready")
	as := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder"}
	maps.Copy(as, env)
	held := clitest.Start(t, isolate.TempDir(t), as, "job", "heavy-test", "--", "sh", "-c", "echo up > "+ready+"; exec sleep 300")
	defer held.Stop()
	until := func(what string, within time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(within); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("%s: not within %s:\n%s", what, within, held.Out())
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	var list string
	until("skein job lists builder's quiet run stalled", after+2*time.Minute, func() bool {
		list = run("job").Out()
		return strings.Contains(list, "stalled") && strings.Contains(list, "no CPU time since")
	})

	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if _, err := engine.Own(t.Context(), spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = engine.LetGo(t.Context(), "tidy") }()
	var inbox string
	until("the round names the stalled slot to builder's lead", 3*time.Minute, func() bool {
		inbox = enginetest.Inbox(t, env, "tidy", "lead")
		return strings.Contains(inbox, "slot stalled for") && strings.Contains(inbox, "has used no CPU time")
	})
	if strings.Contains(inbox, "skein job stop") && !strings.Contains(inbox, "nothing was ended") {
		t.Errorf("the lead's note ends the run for it, where it or its lead decides:\n%s", inbox)
	}
}
