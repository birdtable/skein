package cmd

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
)

// A session at a permission prompt waits on a person whatever its
// permission mode, bypassPermissions too, where Claude still asks for some
// calls (B-602, #401). Each mode's payload, as Claude writes it, goes
// through the hook's own reading and record, and status and the app both
// say waiting on the prompt, from the hook. The list still says busy, as it
// did that night.
//
// What it costs when this fails: an agent sits at a prompt all night while
// skein shows it working, and its person ends the session to get it back.
func TestPermissionPromptReadsWaitingInEveryMode(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads and liveness
	const session = "11111111-1111-4111-8111-111111111111"
	cfg := readtest.Config(t)
	table := readtest.Table()
	swap(t, &liveness, func(pid int, start string) spec.Tri {
		if table.Alive(pid, start) {
			return spec.Yes
		}
		return spec.No
	})
	reads, err := runclaude.Records{Dir: filepath.Join(cfg.ClaudeDir, "sessions")}.Sessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f, err := rostertree.LoadRoster(envDirs(t), filepath.Join(readtest.Root(), "acme", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	f.Home = readtest.Home()
	for _, mode := range runclaude.PermissionModes() {
		for _, native := range []string{
			`"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"git push"}`,
			`"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission"`,
		} {
			raw := fmt.Sprintf(`{"session_id":%q,"permission_mode":%q,%s}`, session, mode, native)
			rows := []spec.LastHook{recorded(t, raw)}
			cfg.LastHooks = rowsOf(rows)
			swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: rows} })

			want := said{string(contract.WaitingOnYou), contract.SourceHook}
			if got := viewSays(t, cfg, "acme")["hub"]; got != want {
				t.Errorf("%s, %s: the app says %+v, want %+v", mode, native, got, want)
			}
			st := statusRead{dirs: envDirs(t)}.report(t.Context(), f, reads)
			i := slices.IndexFunc(st.Agents, func(a AgentStatus) bool { return a.Name == "hub" })
			if i < 0 {
				t.Fatalf("%s: status read no hub", mode)
			}
			if a := st.Agents[i]; (said{a.State, a.Source}) != want || contract.Need(a.Note) != contract.NeedPermission {
				t.Errorf("%s, %s: status says %q from %q, %q", mode, native, a.State, a.Source, a.Note)
			}
		}
	}
}

// recorded is raw, a payload of hub's as Claude wrote it, as the hook
// records it and the Engine's rows hold it.
func recorded(t *testing.T, raw string) spec.LastHook {
	t.Helper()
	in, err := runclaude.ParseEvent([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var line event.Event
	d := hooks.Deps{Env: hooks.Env{Project: "acme", Agent: "hub"}, Now: func() time.Time { return readtest.Now.Add(-time.Minute) }}
	d.Record = func(_ paths.Dirs, ev event.Event) error { line = ev; return nil }
	if err := hooks.Record(t.Context(), in, d); err != nil {
		t.Fatal(err)
	}
	why, ok := line.Data["why"].(string)
	if !ok {
		t.Fatalf("%s: the hook recorded no why: %+v", raw, line)
	}
	return spec.LastHook{Session: line.Session, Agent: line.Agent, Kind: line.Kind, Why: why, At: line.TS}
}
