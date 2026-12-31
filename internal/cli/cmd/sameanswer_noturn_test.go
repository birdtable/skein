package cmd

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
)

// A live session at its prompt that has had no turn reads idle in status and
// in the view, from Claude's own record and from the hook's session start.
//
// What it costs when this fails: an agent started with no prompt reads
// starting in the app for as long as nobody writes to it, and idle in status.
func TestASessionWithNoTurnYetReadsIdleInStatusAndTheView(t *testing.T) {
	const session = "22222222-2222-4222-8222-222222222222"
	started := []spec.LastHook{{Session: session, Agent: "shop-lead", Kind: event.SessionStart, At: readtest.Now}}
	for name, c := range map[string]struct {
		rows   []spec.LastHook
		source string
	}{
		"its record":        {nil, spec.SourceRecord},
		"its session start": {started, contract.SourceHook},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := readtest.Config(t)
			t.Setenv("CLAUDE_CONFIG_DIR", cfg.ClaudeDir)
			cwd := filepath.Join(readtest.Home(), "agents", "shop-lead")
			record := `{"pid": 4202, "procStart": "Wed Oct 21 11:05:00 2026", "sessionId": "` + session + `", "cwd": ` + strconv.Quote(cwd) +
				`, "name": "shop-lead", "status": "idle", "startedAt": 1792580000000, "statusUpdatedAt": 1792580000000, "version": "2.1.304", "kind": "interactive"}`
			for path, holds := range map[string]string{
				filepath.Join(cfg.ClaudeDir, "sessions", "4202.json"):               record,
				filepath.Join(transcript.Dir(cfg.ClaudeDir, cwd), session+".jsonl"): `{"type": "mode", "mode": "normal", "sessionId": "` + session + `"}` + "\n",
			} {
				if _, err := os.Stat(path); err != nil {
					t.Fatal(err) // the made-up machine's own file, which this replaces
				}
				if err := os.WriteFile(path, []byte(holds), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			table := readtest.Table()
			swap(t, &liveness, func(pid int, start string) spec.Tri {
				if table.Alive(pid, start) {
					return spec.Yes
				}
				return spec.No
			})
			cfg.Dirs.State = envDirs(t).State
			cfg.LastHooks = rowsOf(c.rows)
			swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: c.rows} })
			reads, err := runclaude.Records{Dir: filepath.Join(cfg.ClaudeDir, "sessions")}.Sessions(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			f, err := rostertree.LoadRoster(envDirs(t), filepath.Join(readtest.Root(), "acme", "skein.toml"))
			if err != nil {
				t.Fatal(err)
			}
			f.Home = readtest.Home()
			want := said{string(contract.Idle), c.source}
			if got := saidIn(snapshotOf(t, cfg, "acme"))["shop-lead"]; got != want {
				t.Errorf("the view says %q from %q, want %q from %q", got.state, got.source, want.state, want.source)
			}
			for _, a := range (statusRead{dirs: envDirs(t)}).report(t.Context(), f, reads).Agents {
				if got := (said{a.State, a.Source}); a.Name == "shop-lead" && got != want {
					t.Errorf("status says %q from %q (%s), want %q from %q", got.state, got.source, a.Why, want.state, want.source)
				}
			}
		})
	}
}
