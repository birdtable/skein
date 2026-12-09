package acceptance

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// After a journey through the binary, with the Engine up (a start, its
// session's hook events, a stop and an instance's run), every file skein
// wrote in its state folder is a database or its write-ahead log, the
// Engine's socket or lock, a file an agent's FileChanged hook watches (its
// wake and its stand-down request), the files its runtime is handed, or a
// log. An agent's scratch, TMPDIR and shims are the agent's, and are not
// looked in. What skein once kept in a file beside them (an agent's binding
// and last launch, the fleet's holds, an instance's record, the fleets the
// Engine owned) is a row now, and a file of any other kind is named. The
// files not yet moved to rows are named in notYetRows, which only shrinks.
//
// What it costs when this fails: a fact lives in a file beside the
// databases, a second truth that the databases' backup, export and restore
// leave behind.
func TestAJourneyLeavesOnlyDatabasesInTheStateFolder(t *testing.T) {
	t.Parallel()
	dir, env, run := oneBuilder(t)
	roomForTwo(t, filepath.Join(dir, "skein.toml"))
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder --apply: exit %d:\n%s", r.Code, r.Out())
	}
	session := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder", "CLAUDE_PID": ""}
	maps.Copy(session, env)
	folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	const sid = `"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","cwd":"` // the session builder's start launched
	for _, ev := range []struct{ name, payload string }{
		{"SessionStart", `{` + sid + folder + `","source":"startup"}`},
		{"UserPromptSubmit", `{` + sid + folder + `","hook_event_name":"UserPromptSubmit","prompt":"take #7"}`},
		{"Stop", `{` + sid + folder + `","hook_event_name":"Stop"}`},
	} {
		if r := clitest.RunStdin(t, folder, session, ev.payload, "hook", "claude", ev.name); r.Code != 0 {
			t.Errorf("hook claude %s: exit %d:\n%s", ev.name, r.Code, r.Out())
		}
	}
	if r := run("run", "reviewer", "read the diff", "--apply"); r.Code != 0 {
		t.Errorf("run reviewer --apply: exit %d:\n%s", r.Code, r.Out())
	}
	// the stop holds builder down before it asks; the fake session never
	// stands down, so the wait ends not ready, and the hold stays
	if r := run("stop", "builder", "--apply", "--wait", "1s"); !strings.Contains(r.Out(), "is held") {
		t.Errorf("stop builder --apply: exit %d, want it held:\n%s", r.Code, r.Out())
	}
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	for _, rel := range notTheDatabases(t, state) {
		t.Errorf("%s is in the state folder, and is no database, Engine's file, watched file, runtime's file or log", rel)
	}
}

// roomForTwo raises the roster's cap at path to two, so an instance runs
// beside the agent.
func roomForTwo(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // the case's own roster
	if err != nil {
		t.Fatal(err)
	}
	capLine := regexp.MustCompile(`(?m)^cap *= *\d+$`)
	if !capLine.Match(b) {
		t.Fatalf("the roster sets no cap:\n%s", b)
	}
	if err := os.WriteFile(path, capLine.ReplaceAll(b, []byte("cap = 2")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// notTheDatabases is each file under state, by its path from it, that is
// none of what the state folder holds, the agents' own folders left out.
func notTheDatabases(t *testing.T, state string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(state, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(state, p)
		rel = filepath.ToSlash(rel)
		switch {
		case e.IsDir() && agentsOwn(rel):
			return filepath.SkipDir
		case !e.IsDir() && !stateFile(rel):
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// agentsOwn is whether rel is a folder an agent keeps: its scratch, its
// TMPDIR or its shims, under <project>/agents/<agent>/.
func agentsOwn(rel string) bool {
	parts := strings.Split(rel, "/")
	return len(parts) == 4 && parts[1] == "agents" && (parts[3] == "scratch" || parts[3] == "tmp" || parts[3] == "bin")
}

// notYetRows are the files of the state folder that hold what is not yet a
// row, each with what it holds: a row moved into a database takes its line
// out.
//
//nolint:gochecknoglobals // the test's data, read only
var notYetRows = map[*regexp.Regexp]string{
	regexp.MustCompile(`^projects\.toml$`):                            "the registry of the machine's projects",
	regexp.MustCompile(`^engine/last-up$`):                            "when a person's up last ran",
	regexp.MustCompile(`^[a-z0-9-]+/agents/[a-z0-9-]+/config/[^/]+$`): "the configs an agent was started with, and which it started with last",
}

// stateFile is whether rel is a file the state folder holds: a database or
// its write-ahead log, the Engine's socket record or its lock and the note
// beside it, an agent's wake file or stand-down request, which its
// FileChanged hook watches, the settings and MCP servers its runtime is
// handed, a log, or one of notYetRows.
func stateFile(rel string) bool {
	base, parts := filepath.Base(rel), strings.Split(rel, "/")
	inAgent := len(parts) == 4 && parts[1] == "agents"
	switch {
	case strings.HasSuffix(base, ".duckdb"), strings.HasSuffix(base, ".duckdb.wal"),
		rel == "engine/socket", rel == "engine.lock", rel == "engine.lock.note",
		inAgent && (base == "wake" || base == "standdown" || base == "settings.json" || base == "mcp.json"),
		strings.HasSuffix(base, ".log"):
		return true
	}
	for re := range notYetRows {
		if re.MatchString(rel) {
			return true
		}
	}
	return false
}
