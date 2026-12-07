package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// grown is a confined machine for a project in dir: its own config, state
// and data folders and one config home, with claude the fake.
// stateOf is skein's state folder for the home env names, as paths.State finds it, so a
// test hands it to a function as a value and sets no variable of the process.
func stateOf(env map[string]string) string { return filepath.Join(env["XDG_STATE_HOME"], "skein") }

// appendSpoolIn writes e as one line of its day's file in the spool under state, as
// spool.Append does under the state folder it is handed, so a case needs no t.Setenv.
func appendSpoolIn(state string, e spool.Event) error {
	e.V, e.TS = spool.Version, e.TS.UTC()
	e.ID = spool.NewID(e.TS)
	line, err := spool.Encode(e)
	if err != nil {
		return err
	}
	dir := filepath.Join(state, e.Project, "events")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(spool.Day(dir, e.TS), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // a test's own state folder
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // the write's error is the one returned
	_, err = f.Write(line)
	return err
}

// grown is a confined machine with a skein-engine up on its state folder,
// which a stop and a hook ask.
func grown(t *testing.T) (dir string, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run = ungrown(t)
	enginetest.Start(t, dir, env)
	return dir, env, run
}

// ungrown is grown's machine with no Engine, for a case that starts its own
// or holds what skein does without one.
func ungrown(t *testing.T) (dir string, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	dir = t.TempDir()
	env = map[string]string{
		"XDG_CONFIG_HOME": t.TempDir(), "XDG_STATE_HOME": t.TempDir(), "XDG_DATA_HOME": t.TempDir(),
		"CLAUDE_CONFIG_DIR": clitest.SignedIn(t, t.TempDir()),
	}
	run = func(args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, dir, env, args...)
	}
	return dir, env, run
}

// The whole way: a solo project becomes a team of three
// and goes back to solo, through the binary. Every dry run writes nothing
// (R1); the first agent's config hash never moves; and the roster it ends
// with is the one init wrote, byte for byte.
//
// What it costs when this fails: a POC moved to a team can't be moved
// back, or moving it changes the agent that was there all along.
func TestASoloProjectBecomesATeamOfThreeAndGoesBack(t *testing.T) {
	t.Parallel()
	dir, _, run := grown(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	solo, _ := os.ReadFile(roster)
	if n := strings.Count(string(solo), "\n"); n > 8 {
		t.Errorf("the solo roster is %d lines:\n%s", n, solo)
	}
	if r := run("check", "--suggest"); r.Code != 0 || strings.Contains(r.Out(), "warning") || !strings.Contains(r.Out(), "nothing to split") {
		t.Errorf("check on one agent: exit %d:\n%s", r.Code, r.Out())
	}
	hash := hashOf(t, run("config", "show", "builder", "--json").Stdout)
	same := func(step string) {
		t.Helper()
		if h := hashOf(t, run("config", "show", "builder", "--json").Stdout); h != hash {
			t.Errorf("%s changed builder's config: %s to %s", step, hash, h)
		}
	}
	unchanged := func(args ...string) {
		t.Helper()
		was, _ := os.ReadFile(roster)
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
		if now, _ := os.ReadFile(roster); string(now) != string(was) {
			t.Fatalf("%v is a dry run, and wrote", args)
		}
	}

	unchanged("team", "core")
	if r := run("team", "core", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "config "+hash+" unchanged, so nothing restarts") {
		t.Fatalf("team: exit %d:\n%s", r.Code, r.Out())
	}
	same("team")
	if r := run("add", "e2e", "--kind", "e2e", "--team", "core", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	same("add")
	if r := run("config", "show", "e2e"); r.Code != 0 || !strings.Contains(r.Stdout, "kinds/e2e.toml:4") {
		t.Errorf("e2e: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("check"); r.Code != 0 || !strings.Contains(r.Stdout, "ok  3 agents, 1 team") {
		t.Errorf("a team of three: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("status", "--tree", "--json"); r.Code != 0 || !strings.Contains(r.Stdout, `"reportsTo": "lead"`) {
		t.Errorf("status: exit %d:\n%s", r.Code, r.Out())
	}

	unchanged("remove", "e2e")
	if r := run("remove", "lead"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "lead is team core's lead") {
		t.Errorf("the lead of three: exit %d:\n%s", r.Code, r.Out())
	}
	for _, name := range []string{"e2e", "lead"} {
		if r := run("remove", name, "--apply"); r.Code != 0 {
			t.Fatalf("remove %s: exit %d:\n%s", name, r.Code, r.Out())
		}
	}
	same("remove")
	if back, _ := os.ReadFile(roster); string(back) != string(solo) {
		t.Errorf("back to solo is not the roster init wrote:\n%s", back)
	}
	if r := run("check"); r.Code != 0 || !strings.Contains(r.Stdout, "ok  1 agent, 0 teams") {
		t.Errorf("solo again: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("config", "diff", "builder"); r.Code != ending.Code(ending.Failed) {
		t.Errorf("config diff with no start recorded: exit %d", r.Code)
	}
}

// Through the binary: an agent whose worktree holds a file that is
// not committed is not removed, and the refusal names the file (R3).
//
// What it costs when this fails: downsizing loses work.
func TestRemoveRefusesAWorktreeWithUnsavedWork(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("init", "--project", "tidy", "--repo", "me/tidy", "--apply")
	run("add", "e2e", "--kind", "e2e", "--apply")
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "e2e")
	gitDir(t, wt)
	if err := os.WriteFile(filepath.Join(wt, "notes.txt"), []byte("not saved"), 0o600); err != nil {
		t.Fatal(err)
	}
	was, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	for _, args := range [][]string{{"remove", "e2e"}, {"remove", "e2e", "--apply"}} {
		r := run(args...)
		if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "1 path not committed: notes.txt") || !strings.Contains(r.Out(), "not saved, so it stays") {
			t.Errorf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "skein.toml")); string(now) != string(was) {
		t.Error("a refused remove wrote the roster")
	}
}

// gitDir makes dir a git repository with no commits, by hand: the tests run
// no git of their own (R8), and git status reads this as any other.
func gitDir(t *testing.T, dir string) {
	t.Helper()
	for _, d := range []string{"objects", "refs/heads"} {
		if err := os.MkdirAll(filepath.Join(dir, ".git", d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"HEAD": "ref: refs/heads/main\n", "config": "[core]\n\trepositoryformatversion = 0\n\tbare = false\n"} {
		if err := os.WriteFile(filepath.Join(dir, ".git", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// adopt through the binary, with the fake claude listing a session
// in each of two config homes: one inside the project's home is adopted
// and bound, and one outside it is refused until --dir.
//
// What it costs when this fails: a POC on a second account can't join, or
// one outside the project joins without a word.
func TestAdoptTakesASessionFromEitherHome(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("init", "--project", "tidy", "--repo", "me/tidy", "--apply")
	home := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy")
	work, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "agents", "poc"), 0o700); err != nil {
		t.Fatal(err)
	}
	entry := func(id, name, cwd string) string {
		return fmt.Sprintf(`[{"sessionId":%q,"pid":%d,"cwd":%q,"name":%q,"kind":"interactive","status":"busy","startedAt":1}]`, id, os.Getpid(), cwd, name)
	}
	files := map[string]string{
		filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"):    entry("aaaaaaaa-1111-4111-8111-111111111111", "spike", outside),
		filepath.Join(work, "fake-agents.json"):                        entry("bbbbbbbb-1111-4111-8111-111111111111", "poc", filepath.Join(home, "agents", "poc")),
		filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml"): string(enginetest.Machine("[accounts]\nhomes = [{ label = \"work\", dir = \"" + work + "\" }]\n")),
	}
	for p, body := range files {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r := run("adopt", "poc", "--as", "poc"); r.Code != 0 || !strings.Contains(r.Out(), "in the work home") {
		t.Fatalf("adopt dry run: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("adopt", "poc", "--as", "poc", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("status", "--json"); r.Code != 0 || !strings.Contains(r.Stdout, `"session": "bbbbbbbb-1111-4111-8111-111111111111"`) {
		t.Errorf("status after adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("config", "show", "poc"); r.Code != 0 || !strings.Contains(r.Stdout, "agents/poc.toml:2") {
		t.Errorf("poc's account: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("adopt", "aaaaaaaa-1111-4111-8111-111111111111", "--as", "spike", "--apply"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "outside the project's home") {
		t.Errorf("outside: exit %d:\n%s", r.Code, r.Out())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "skein.toml")); strings.Contains(string(b), "spike") {
		t.Error("a refused adopt wrote the roster")
	}
	if r := run("adopt", "spike", "--as", "spike", "--dir", "--apply"); r.Code != 0 {
		t.Errorf("--dir: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("check"); r.Code != 0 || !strings.Contains(r.Stdout, "ok  3 agents") {
		t.Errorf("check: exit %d:\n%s", r.Code, r.Out())
	}
}

// A session that runs and that no launcher of skein's holds (here
// adopted, as one started by hand, in Superset or with claude --bg is) is
// left by the plan and counted against the cap, and stop refuses it with
// refused instead of calling it not running while status reads it working.
//
// What it costs when this fails: up starts a second claude in the same
// worktree beside the first, and stop says "done ... is not running" and
// exits 0 while the session goes on (second live trial, 2026-10-21).
func TestASessionOutsideTheLauncherIsLeftAndRefused(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("init", "--project", "tidy", "--repo", "me/tidy", "--apply")
	home := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy")
	if err := os.MkdirAll(filepath.Join(home, "agents", "poc"), 0o700); err != nil {
		t.Fatal(err)
	}
	list := fmt.Sprintf(`[{"sessionId":"bbbbbbbb-1111-4111-8111-111111111111","pid":%d,"cwd":%q,"name":"poc","kind":"background","status":"idle","startedAt":1}]`,
		os.Getpid(), filepath.Join(home, "agents", "poc"))
	p := filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("adopt", "poc", "--as", "poc", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("plan"); strings.Contains(r.Out(), "start      poc") || strings.Contains(r.Out(), "resume     poc") ||
		!strings.Contains(r.Out(), "poc                 runs outside skein's launcher, idle") {
		t.Errorf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roster, []byte(regexp.MustCompile(`(?m)^cap\s*=.*$`).ReplaceAllString(string(b), "cap = 1")), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("plan"); !strings.Contains(r.Out(), "queued 1st   builder             cap 1 reached (1 running)") {
		t.Errorf("plan under cap 1: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("stop", "poc", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "poc runs outside skein's launcher (idle)") || strings.Contains(r.Out(), "is not running") {
		t.Errorf("stop: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("stop", "--all", "--apply", "--wait", "1s"); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "0 stood down clean, 1 refused") {
		t.Errorf("stop --all: exit %d:\n%s", r.Code, r.Out())
	}
}

// A hub the roster names before adopt, whose session runs where the
// operator started it: until adopt binds it, its report waits; once it is
// bound, the plan reads it at its prompt from Claude's own list and starts
// the report, and plan, status and doctor say its guards are off. Nothing
// refuses for it.
//
// What it costs when this fails: the operator's own session can't be the
// hub without ending it, or it is the hub with no word that its ask guard
// and push gate are off.
func TestAnAdoptedHubRunsItsTeamWithItsGuardsOff(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("init", "--project", "tidy", "--repo", "me/tidy", "--apply")
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(b), `builder = { kind = "builder", repo = "me/tidy" }`,
		"hub = { kind = \"lead\", repo = \"me/tidy\" }\nbuilder = { kind = \"builder\", reports_to = \"hub\", repo = \"me/tidy\" }", 1)
	src = regexp.MustCompile(`(?m)^cap\s*=.*$`).ReplaceAllString(src, "cap = 2")
	if err := os.WriteFile(roster, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	ops := t.TempDir()
	list := fmt.Sprintf(`[{"sessionId":"cccccccc-1111-4111-8111-111111111111","pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1}]`,
		os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("check"); r.Code != 0 {
		t.Fatalf("check, the hub declared and bound to nothing: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("plan"); !strings.Contains(r.Out(), "builder             waits for its parent hub to be at its prompt") {
		t.Errorf("plan before adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("adopt", "ops", "--as", "hub", "--dir", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	// builder's folder is there, so its start needs no worktree
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("plan"); !strings.Contains(r.Out(), "would start      builder") ||
		!strings.Contains(r.Out(), "hub                 runs outside skein's launcher, idle: guards off (adopted, runs outside skein); restart through skein to turn them on") {
		t.Errorf("plan after adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("status"); r.Code != 0 || !strings.Contains(r.Out(), "guards off (adopted, runs outside skein); restart through skein to turn them on") {
		t.Errorf("status: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("status", "--json"); !strings.Contains(r.Stdout, `"adopted": true`) {
		t.Errorf("status --json:\n%s", r.Out())
	}
	if r := run("doctor"); !strings.Contains(r.Out(), "warning: hub: guards off (adopted, runs outside skein): no ask guard and no push gate") {
		t.Errorf("doctor: exit %d:\n%s", r.Code, r.Out())
	}
}

// The hub is adopted by its session id, and a second,
// unrelated session runs in the same folder. The hub is its bound session,
// idle, and the other is listed as nobody's: plan leaves the hub with its
// guards off, the cap counts it once, and nothing starts a second hub.
//
// What it costs when this fails: status says "hub unknown, 2 sessions
// match this agent", the plan says "would start hub declared, not running",
// and up --apply starts a second hub beside the operator's own session.
func TestABoundHubBesideAnotherSessionInItsFolderIsTheHub(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("init", "--project", "tidy", "--repo", "me/tidy", "--apply")
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(b), `builder = { kind = "builder", repo = "me/tidy" }`,
		"hub = { kind = \"lead\", repo = \"me/tidy\" }\nbuilder = { kind = \"builder\", reports_to = \"hub\", repo = \"me/tidy\" }", 1)
	src = regexp.MustCompile(`(?m)^cap\s*=.*$`).ReplaceAllString(src, "cap = 1")
	if err := os.WriteFile(roster, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	ops := t.TempDir()
	list := fmt.Sprintf(`[{"sessionId":"cccccccc-1111-4111-8111-111111111111","pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1},`+
		`{"sessionId":"dddddddd-1111-4111-8111-111111111111","pid":%d,"cwd":%q,"name":"side","kind":"interactive","status":"busy","startedAt":2}]`,
		os.Getpid(), ops, os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("adopt", "cccccccc-1111-4111-8111-111111111111", "--as", "hub", "--dir", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	var st struct {
		Agents []struct{ Name, State, Why, Session string }
		Others []struct{ Name string }
	}
	r := run("status", "--json")
	if err := json.Unmarshal([]byte(r.Stdout), &st); err != nil {
		t.Fatalf("status --json: %v:\n%s", err, r.Out())
	}
	for _, a := range st.Agents {
		if a.Name == "hub" && (a.State != "idle" || a.Session != "cccccccc-1111-4111-8111-111111111111") {
			t.Errorf("hub is %q (%s) in %s, want idle in its bound session", a.State, a.Why, a.Session)
		}
	}
	if len(st.Others) != 1 || st.Others[0].Name != "side" {
		t.Errorf("others: %+v", st.Others)
	}
	if r := run("status", "--tree"); strings.Contains(r.Out(), "sessions match") || !regexp.MustCompile(`hub\b.*idle`).MatchString(r.Out()) {
		t.Errorf("status --tree: exit %d:\n%s", r.Code, r.Out())
	}
	r = run("plan")
	if strings.Contains(r.Out(), "start      hub") ||
		!strings.Contains(r.Out(), "hub                 runs outside skein's launcher, idle: guards off (adopted, runs outside skein); restart through skein to turn them on") ||
		!strings.Contains(r.Out(), "queued 1st   builder             cap 1 reached (1 running)") {
		t.Errorf("plan: exit %d:\n%s", r.Code, r.Out())
	}
}
