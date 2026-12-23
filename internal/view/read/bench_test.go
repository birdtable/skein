package read_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// bench is a reader over a made-up fleet of n agents, each with a live
// record and a transcript a day for days days: about 60 lines each, a
// prompt, tool calls and their results, and a message each way.
func bench(tb testing.TB, n, days int) *read.Reader {
	tb.Helper()
	return read.New(benchConfig(tb, n, days))
}

// benchFolder is the worktree of the made-up fleet's agent name: under an
// absolute home, as a roster's is on every system.
func benchFolder(name string) string {
	home, err := filepath.Abs("/bench-home")
	if err != nil {
		panic(err)
	}
	return filepath.Join(home, "agents", name)
}

// benchTranscripts is where Claude keeps that agent's transcripts under
// claude.
func benchTranscripts(claude, name string) string {
	return read.ProjectDir(claude, benchFolder(name))
}

func benchConfig(tb testing.TB, n, days int) read.Config {
	tb.Helper()
	cfg := readtest.Config(tb)
	claude := tb.TempDir()
	cfg.ClaudeDir, cfg.ClaudeHome = claude, claude
	var roster strings.Builder
	roster.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 40\nhome = '" + filepath.Dir(filepath.Dir(benchFolder("hub"))) + "'\n")
	table := proc.Table{}
	_ = os.MkdirAll(filepath.Join(claude, "sessions"), 0o700)
	var wg sync.WaitGroup
	errs := make(chan error, n)
	var dirs []string
	for i := 0; i < n; i++ {
		name := "hub"
		parent := ""
		if i > 0 {
			name, parent = fmt.Sprintf("builder-%d", i), "reports_to = \"hub\"\n"
		}
		fmt.Fprintf(&roster, "\n[[agent]]\nname = %q\nrole = %q\nrepo = \"acme/shop\"\nworktree = %q\ncontext = 200_000\n%s", name, map[bool]string{true: "orchestrator", false: "builder"}[i == 0], name, parent)
		pid := 5000 + i
		start := fmt.Sprintf("Wed Oct 21 0%d:00:00 2026", i%10)
		table[pid] = proc.Proc{PID: pid, PPID: 1, Name: "claude", Start: start, RSS: 300 << 20, CPU: 2}
		table[pid+1000] = proc.Proc{PID: pid + 1000, PPID: pid, Name: "node", Start: start, RSS: 50 << 20}
		dir := benchTranscripts(claude, name)
		_ = os.MkdirAll(dir, 0o700)
		dirs = append(dirs, dir)
		current := fmt.Sprintf("%08d-0000-4000-8000-%012d", i, days-1)
		// each agent's month is written beside the others': the time is the
		// file system's, one call after another, which a loaded machine makes
		// wait its turn for a core each time (9 s of 12 at load 43)
		wg.Go(func() {
			for d := range days {
				sid := fmt.Sprintf("%08d-0000-4000-8000-%012d", i, d)
				day := readtest.Now.AddDate(0, 0, -(days - 1 - d)).Add(-6 * time.Hour)
				if err := writeSession(filepath.Join(dir, sid+".jsonl"), sid, benchFolder(name), day, i, n); err != nil {
					errs <- err
					return
				}
			}
		})
		status := []string{"busy", "idle", "waiting"}[i%3]
		rec := fmt.Sprintf(`{"pid":%d,"procStart":%q,"sessionId":%q,"cwd":%q,"name":%q,"status":%q,"startedAt":1,"statusUpdatedAt":1792587000000,"version":"2.1.304"}`,
			pid, start, current, benchFolder(name), name, status)
		_ = os.WriteFile(filepath.Join(claude, "sessions", fmt.Sprintf("%d.json", pid)), []byte(rec), 0o600)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		tb.Fatal(err)
	}
	// and removed the same way, before the temp folder's own cleanup walks
	// what is left one file at a time
	tb.Cleanup(func() {
		var rm sync.WaitGroup
		for _, d := range dirs {
			rm.Go(func() { _ = os.RemoveAll(d) })
		}
		rm.Wait()
	})
	f, err := rostertree.ParseRoster("bench.toml", []byte(roster.String()))
	if err != nil {
		tb.Fatal(err)
	}
	cfg.Projects = func() ([]projectscope.Project, error) {
		return []projectscope.Project{{Name: "acme", File: "bench.toml", Status: projectscope.OK, Formation: f}}, nil
	}
	cfg.Procs = func() (proc.Table, error) { return table, nil }
	zero := 0
	cfg.Git = func(context.Context, string) (gitread.State, error) {
		return gitread.State{Branch: "main", Dirty: &zero, Unpushed: &zero}, nil
	}
	return cfg
}

func writeSession(path, sid, cwd string, start time.Time, i, n int) error {
	var b strings.Builder
	line := func(at time.Time, typ, content string) {
		fmt.Fprintf(&b, `{"type":%q,"timestamp":%q,"sessionId":%q,"cwd":%q,"uuid":"u","isSidechain":false,"message":%s}`+"\n",
			typ, at.UTC().Format(time.RFC3339Nano), sid, cwd, content)
	}
	at := start
	line(at, "user", `{"role":"user","content":"Pick up your next ticket from the board."}`)
	peer := fmt.Sprintf("builder-%d", (i%(n-1))+1)
	for k := 0; k < 28; k++ {
		at = at.Add(time.Minute)
		id := fmt.Sprintf("t%d", k)
		tool, input := "Read", `{"file_path":"/bench-home/agents/x/file.go"}`
		switch k % 7 {
		case 3:
			tool, input = "Bash", `{"command":"go test ./... -run TestGate"}`
		case 5:
			tool, input = "mcp__github__get_pull_request", `{"number":41}`
		case 6:
			tool, input = "SendMessage", fmt.Sprintf(`{"to":%q,"message":"ticket %d is green"}`, peer, k)
		}
		line(at, "assistant", fmt.Sprintf(`{"id":"m%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"working on it, step %d of the ticket"},{"type":"tool_use","id":%q,"name":%q,"input":%s}],"usage":{"input_tokens":12,"output_tokens":80,"cache_read_input_tokens":%d,"cache_creation_input_tokens":300}}`, k, k, id, tool, input, 20000+k*1000))
		line(at.Add(2*time.Second), "user", fmt.Sprintf(`{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"%s"}]}`, id, strings.Repeat("output ", 40)))
	}
	line(at.Add(time.Minute), "user", `{"role":"user","content":"<cross-session-message from=\"hub\">ticket 6 is green</cross-session-message>"}`)
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return err
	}
	last := at.Add(time.Minute)
	return os.Chtimes(path, last, last)
}
