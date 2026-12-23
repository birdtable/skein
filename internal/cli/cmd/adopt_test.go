package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// homes is a confined machine with two config homes, the default and
// work, each listing the sessions given by the fake claude, and a solo
// project. It returns the roster, the project's home and a folder outside it.
func homes(t *testing.T, def, work map[string]string) (roster, home, outside string) {
	t.Helper()
	roster, _ = grow(t, &fakeLife{})
	home = filepath.Join(envDirs(t).Data, "tidy")
	outside = t.TempDir()
	defDir, workDir := os.Getenv("CLAUDE_CONFIG_DIR"), t.TempDir()
	n := 0
	list := func(dir string, sessions map[string]string) {
		var rows []string
		for name, cwd := range sessions {
			n++
			id := fmt.Sprintf("%08x-1111-4111-8111-111111111111", n)
			rows = append(rows, fmt.Sprintf(`{"sessionId":%q,"pid":%d,"cwd":%q,"name":%q,"kind":"interactive","status":"idle","startedAt":1}`,
				id, os.Getpid(), strings.NewReplacer("<home>", home, "<out>", outside).Replace(cwd), name))
		}
		if err := os.WriteFile(filepath.Join(dir, "fake-agents.json"), []byte("["+strings.Join(rows, ",")+"]"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list(defDir, def)
	list(workDir, work)
	cfg := filepath.Join(envDirs(t).Config)
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "machine.toml"), []byte("[accounts]\nhomes = [{ label = \"work\", dir = '"+workDir+"' }]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return roster, home, outside
}

// adopt finds a session in any config home by its name, adds its
// line and binds the agent to it, a dry run first (R1, R2). A session in
// <home>/agents/<as> needs no dir; one outside the home is refused, or
// adopted where it is with --dir, on the account of the home it runs in.
//
// What it costs when this fails: a POC's conversation is lost when it
// joins the roster, or a session outside the project is taken in silently.
func TestGoldenAdoptBindsASessionFromAnyHome(t *testing.T) {
	roster, home, outside := homes(t,
		map[string]string{"poc": "<home>/agents/poc"},
		map[string]string{"spike": "<out>"})
	if err := os.MkdirAll(filepath.Join(home, "agents", "poc"), 0o700); err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string { return slashed(slashed(s, home, "<home>"), outside, "<out>") }
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)

	dryRun(t, true)
	out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "poc", As: "poc", Now: at}) })
	if b, _ := os.ReadFile(roster); code != 0 || string(b) != soloRoster {
		t.Fatalf("a dry run wrote, or failed (exit %d):\n%s", code, out)
	}
	golden(t, "adopt-dry-run.txt", norm(out))
	if _, err := bound.Read(t.Context(), envDirs(t), "tidy", "poc"); !errors.Is(err, state.ErrNoBinding) {
		t.Errorf("a dry run bound: %v", err)
	}

	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "poc", As: "poc", Now: at}) }); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, err := bound.Read(t.Context(), envDirs(t), "tidy", "poc")
	if err != nil || !strings.HasSuffix(b.SessionID, "-1111-4111-8111-111111111111") || b.Source != SourceAdopt || b.At != at || b.PID == nil {
		t.Errorf("poc's binding: %+v %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(roster), "agents", "poc.toml")); err == nil {
		t.Error("a session in the default home got an account")
	}

	out, code = capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "spike", As: "spike"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "outside the project's home") || !strings.Contains(out, "skein agent import spike --as spike --dir") {
		t.Errorf("outside the home: exit %d:\n%s", code, out)
	}
	if out, code := capture(t, func() int {
		return Adopt(AdoptOptions{File: roster, Session: "spike", As: "spike", Dir: true, Now: at})
	}); code != 0 {
		t.Fatalf("--dir: exit %d:\n%s", code, out)
	}
	r, _ := os.ReadFile(roster)
	golden(t, "adopt-skein.toml", norm(string(r)))
	a, _ := os.ReadFile(filepath.Join(filepath.Dir(roster), "agents", "spike.toml"))
	if !strings.Contains(string(a), `account = "work"`) {
		t.Errorf("agents/spike.toml:\n%s", a)
	}
	if out, code := capture(t, func() int { return Check(roster) }); code != 0 {
		t.Errorf("check: exit %d:\n%s", code, out)
	}
	tr, code := loadTree(envDirs(t), roster)
	if tr == nil {
		t.Fatalf("exit %d", code)
	}
	if e, _ := tr.Resolve("spike"); e.Account != "work" {
		t.Errorf("spike's account: %q", e.Account)
	}
}

// What adopt refuses: a session no home lists (usage), or that may be
// in a home that could not be read (failed); a name two sessions share; one an
// agent has already; a main clone and another agent's folder (refused).
//
// What it costs when this fails: adopt takes a session it cannot place, or another agent's, and two agents share one conversation.
func TestAdoptRefusesWhatItCannotTell(t *testing.T) {
	roster, home, _ := homes(t,
		map[string]string{"dup": "<out>", "clone": "<home>/repos/me/tidy", "squat": "<home>/agents/builder", "ghost": "<home>/agents/ghost"},
		map[string]string{"dup": "<out>", "nested": "<home>/agents/nest/sub", "loose": "<out>"})
	dryRun(t, true)
	for _, c := range []struct {
		o    AdoptOptions
		code int
		want string
	}{
		{AdoptOptions{Session: "nobody", As: "x"}, ending.Code(ending.Usage), "no session has the id or the name nobody"},
		{AdoptOptions{Session: "dup", As: "x"}, ending.Code(ending.Usage), "dup is 2 sessions"},
		{AdoptOptions{Session: "clone", As: "x"}, ending.Code(ending.Refused), "a main clone, which no agent works in"},
		{AdoptOptions{Session: "ghost", As: "x"}, ending.Code(ending.Refused), "the folder of an agent called ghost, so it is adopted --as ghost"},
		{AdoptOptions{Session: "squat", As: "x"}, ending.Code(ending.Usage), "is builder's already"},
		{AdoptOptions{Session: "squat", As: "builder"}, 0, "builder is in skein.toml already, and its line stays as it is"},
		{AdoptOptions{Session: "nested", As: "nest"}, 0, "dir = " + strconv.Quote(filepath.Join(home, "agents", "nest", "sub"))},
		{AdoptOptions{Session: "dup", As: "x", Kind: "e2e", Repo: "me/x", Dir: true}, ending.Code(ending.Usage), "dup is 2 sessions"},
		{AdoptOptions{Session: "loose", As: "x", Kind: "e2e", Repo: "me/x", Dir: true}, 0, "skein agent import loose --as x --kind e2e --repo me/x --dir --apply"},
	} {
		c.o.File = roster
		out, code := capture(t, func() int { return Adopt(c.o) })
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%+v: exit %d, want %d and %q:\n%s", c.o, code, c.code, c.want, out)
		}
	}
	// Bound already: the binding names the session, so the agent has it.
	con.SetDryRun(false)
	if _, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "nested", As: "nest"}) }); code != 0 {
		t.Fatal("adopt")
	}
	con.SetDryRun(true)
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "nested", As: "nest-2"}) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "is nest's already") {
		t.Errorf("bound already: exit %d:\n%s", code, out)
	}
	// A home that can't be read may hold it (R5).
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	if err := os.WriteFile(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "sessions"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "nobody", As: "x"}) }); code != ending.Code(ending.Failed) || !strings.Contains(out, "may be in one") {
		t.Errorf("unread: exit %d:\n%s", code, out)
	}
}

// hubRoster declares the hub before any session is adopted as it, with the
// builder reporting to it and the hub the one that may ask.
const hubRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 2

[phase]
repo = "me/tidy"
file = "phase.json"

[states.building]
unattended = true
ask        = ["hub"]

[agents]
hub     = { kind = "lead", repo = "me/tidy", summary = "The hub." }
builder = { kind = "builder", reports_to = "hub", repo = "me/tidy" }
`

// sessionIDs is each session's id by its name, as the fake claude lists
// them in the home at dir.
func sessionIDs(t *testing.T, dir string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "fake-agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ SessionID, Name string }
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, r := range rows {
		ids[r.Name] = r.SessionID
	}
	return ids
}

// A roster may name the hub before its session is adopted, so the
// others report to it and it may ask from the first line: check takes the
// names, and adopt binds the running session to the declared agent,
// keeping its line but for the dir. It refuses a flag the line contradicts,
// and a hub a live session has; a binding to a session that ended is
// replaced.
//
// What it costs when this fails: the roster can't name its hub until the
// operator's session is adopted, so it is edited by hand after adopt.
func TestAdoptBindsAnAgentTheRosterDeclares(t *testing.T) {
	roster, _, outside := homes(t, map[string]string{"ops": "<out>", "other": "<out>"}, nil)
	if err := os.WriteFile(roster, []byte(hubRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(filepath.Dir(roster), "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(roster), "agents", "hub.md"), []byte("The hub's responsibilities.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return Check(roster) }); code != 0 {
		t.Fatalf("check, the hub declared and bound to nothing: exit %d:\n%s", code, out)
	}
	ids := sessionIDs(t, os.Getenv("CLAUDE_CONFIG_DIR"))
	dryRun(t, true)
	for _, c := range []struct {
		o    AdoptOptions
		code int
		want string
	}{
		{AdoptOptions{Session: "ops", As: "hub"}, ending.Code(ending.Refused), "outside the project's home"},
		{AdoptOptions{Session: "ops", As: "hub", Kind: "builder", Dir: true}, ending.Code(ending.Usage), "hub is in skein.toml already with --kind lead, not builder"},
		{AdoptOptions{Session: "ops", As: "hub", Repo: "me/other", Dir: true}, ending.Code(ending.Usage), "with --repo me/tidy, not me/other"},
		{AdoptOptions{Session: "ops", As: "hub", Kind: "lead", Repo: "me/tidy", Dir: true}, 0, "skein agent import ops --as hub --kind lead --repo me/tidy --dir --apply"},
	} {
		c.o.File = roster
		out, code := capture(t, func() int { return Adopt(c.o) })
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%+v: exit %d, want %d and %q:\n%s", c.o, code, c.code, c.want, out)
		}
	}

	// Bound to a session that still runs: that session has the hub.
	bindTo(t, "tidy", "hub", ids["other"])
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "ops", As: "hub", Dir: true}) }); code != ending.Code(ending.Refused) ||
		!strings.Contains(out, "hub is bound to session "+short(ids["other"])+", which still runs") {
		t.Errorf("bound to a live session: exit %d:\n%s", code, out)
	}
	// Bound to one that ended: the binding is replaced.
	bindTo(t, "tidy", "hub", "99999999-1111-4111-8111-111111111111")
	out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "ops", As: "hub", Dir: true}) })
	if b, _ := os.ReadFile(roster); code != 0 || string(b) != hubRoster || !strings.Contains(out, "hub to session "+ids["ops"]) || !strings.Contains(out, "old binding named session 99999999") {
		t.Fatalf("a dry run over an ended session: exit %d, roster changed %v:\n%s", code, string(b) != hubRoster, out)
	}

	con.SetDryRun(false)
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "ops", As: "hub", Dir: true, Now: at}) }); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, _ := os.ReadFile(roster)
	want := strings.Replace(hubRoster, `summary = "The hub." }`, `summary = "The hub.", dir = `+strconv.Quote(filepath.Clean(outside))+` }`, 1)
	if got := string(b); got != want {
		t.Errorf("the roster, only the hub's dir added:\n%s", got)
	}
	if bd, err := bound.Read(t.Context(), envDirs(t), "tidy", "hub"); err != nil || bd.SessionID != ids["ops"] || bd.Source != SourceAdopt {
		t.Errorf("hub's binding: %+v %v", bd, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(roster), "kinds", "lead.toml")); err == nil {
		t.Error("adopt wrote a kind file for a declared agent")
	}
	if out, code := capture(t, func() int { return Check(roster) }); code != 0 {
		t.Errorf("check after adopt: exit %d:\n%s", code, out)
	}
	// Adopted, the hub's session is live: another can't take it.
	con.SetDryRun(true)
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "other", As: "hub"}) }); code != ending.Code(ending.Refused) ||
		!strings.Contains(out, "which still runs") {
		t.Errorf("the hub taken from its live session: exit %d:\n%s", code, out)
	}
}

// A dir under the person's home goes into skein.toml as ~/..., for
// a new agent and a declared one, so a roster committed to a repo names no
// home folder; check and the agent's folder read it back as the same place.
//
// What it costs when this fails: the roster carries the operator's home
// path, a hand edit before every commit.
func TestAdoptWritesADirUnderHomeAsTilde(t *testing.T) {
	roster, _, outside := homes(t, map[string]string{"ops": "<out>/fleet", "spike": "<out>/spike"}, nil)
	for _, d := range []string{"fleet", "spike"} {
		if err := os.MkdirAll(filepath.Join(outside, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", outside)
	t.Setenv("USERPROFILE", outside) // where Windows has it
	if err := os.WriteFile(roster, []byte(hubRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	for _, o := range []AdoptOptions{{Session: "ops", As: "hub", Dir: true}, {Session: "spike", As: "spike", Dir: true}} {
		o.File = roster
		if out, code := capture(t, func() int { return Adopt(o) }); code != 0 {
			t.Fatalf("%s: exit %d:\n%s", o.As, code, out)
		}
	}
	b, _ := os.ReadFile(roster)
	if !strings.Contains(string(b), `dir = "~/fleet"`) || !strings.Contains(string(b), `dir = "~/spike"`) || strings.Contains(string(b), outside) || strings.Contains(string(b), strings.Trim(strconv.Quote(outside), `"`)) {
		t.Errorf("the dirs, as ~/...:\n%s", b)
	}
	if out, code := capture(t, func() int { return Check(roster) }); code != 0 {
		t.Errorf("check: exit %d:\n%s", code, out)
	}
	tr, code := loadTree(envDirs(t), roster)
	if tr == nil {
		t.Fatalf("exit %d", code)
	}
	a, _ := tr.Formation.Agent("hub")
	if dir, err := tr.Formation.AgentDir(envDirs(t), a); err != nil || dir != filepath.Join(outside, "fleet") {
		t.Errorf("hub's folder: %q %v", dir, err)
	}
}

// A matched entry with no session id or no folder has nothing to
// resume or nowhere to be, and is unread (69).
//
// What it costs when this fails: adopt resumes a session with no id or no folder, and reads as known what it never read (R5).
func TestFindSessionNeedsAnIDAndAFolder(t *testing.T) {
	for _, c := range []struct {
		r    spec.Session
		want string
	}{
		{spec.Session{ShortID: "bg1", Cwd: "/x"}, "names no session id"},
		{spec.Session{SessionID: "s1", Name: "bg1"}, "names no folder"},
	} {
		out, code := capture(t, func() int {
			_, code := findSession([]spec.SessionRead{{Record: c.r}}, nil, "bg1")
			return code
		})
		if code != ending.Code(ending.Failed) || !strings.Contains(out, c.want) {
			t.Errorf("%+v: exit %d:\n%s", c.r, code, out)
		}
	}
	if got := sessionNow(spec.SessionRead{Record: spec.Session{Status: "busy"}}) + "|" + sessionNow(spec.SessionRead{Record: spec.Session{Status: "waiting"}}) + "|" +
		sessionNow(spec.SessionRead{}) + "|" + sessionNow(spec.SessionRead{Record: spec.Session{Status: "odd"}}); got != "is working|is waiting on a person|stays|is odd" {
		t.Errorf("sessionNow: %s", got)
	}
}

// The machine's Lifecycle reads, and only reads: a session that
// matches the agent and whose process is the one that wrote it runs; a
// worktree's dirty paths and unpushed commits are unsaved; anything it
// could not read is unread, never clean (R5). The stand-down and the
// start refuse when the roster will not read.
//
// What it costs when this fails: remove takes out an agent whose session
// runs, or whose work is not pushed, because a reading failed quietly.
func TestTheMachinesLifecycleReadsAndRefusesToAct(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	f, err := formation.Parse("skein.toml", []byte(soloRoster))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := f.Agent("builder")
	tg := target(t.Context(), envDirs(t), f, a)
	mine := spec.SessionRead{Record: spec.Session{SessionID: "s1", PID: 42, Cwd: tg.Dir, ProcStart: "then"}}
	n := func(i int) *int { return &i }
	for _, c := range []struct {
		name   string
		reads  []spec.SessionRead
		unread []string
		listE  error
		start  string
		git    gitread.State
		gitE   error
		mkdir  bool
		want   Settle
	}{
		{name: "no session, no worktree", want: Settle{}},
		{name: "running", reads: []spec.SessionRead{mine}, start: "then", want: Settle{Running: true}},
		{name: "a record its process outlived", reads: []spec.SessionRead{mine}, start: "gone", want: Settle{}},
		{name: "two sessions", reads: []spec.SessionRead{mine, mine}, want: Settle{Unread: "2 sessions match builder"}},
		{name: "its record unread", reads: []spec.SessionRead{{Record: mine.Record, Err: errors.New("torn")}}, want: Settle{Unread: "its session record could not be read: torn"}},
		{name: "a record nobody's", reads: []spec.SessionRead{{Err: errors.New("torn")}}, want: Settle{Unread: "1 session record could not be read, and may be its"}},
		{name: "a home unread", unread: []string{"work: down"}, want: Settle{Unread: "not read: work: down"}},
		{name: "no homes", listE: errors.New("no HOME"), want: Settle{Unread: "could not find Claude's config homes: no HOME"}},
		{name: "clean", mkdir: true, git: gitread.State{Branch: "skein/builder", Dirty: n(0), Unpushed: n(0)}, want: Settle{}},
		{name: "dirty", mkdir: true, git: gitread.State{Branch: "skein/builder", Dirty: n(12), Unpushed: n(2), Paths: []string{"a.go", "b.go"}},
			want: Settle{Unsaved: []string{"12 paths not committed: a.go, b.go and 10 more", "2 commits on skein/builder not pushed"}}},
		{name: "no upstream", mkdir: true, git: gitread.State{Branch: "skein/builder", Dirty: n(0), Why: "the branch has no upstream"},
			want: Settle{Unsaved: []string{"what is unpushed on skein/builder is not known: the branch has no upstream"}}},
		{name: "git fails", mkdir: true, gitE: errors.New("not a repository"), want: Settle{Unread: "could not read its worktree's git status: not a repository"}},
	} {
		swap(t, &listSessions, func(context.Context, paths.Dirs) ([]spec.SessionRead, []string, error) {
			return c.reads, c.unread, c.listE
		})
		swap(t, &readGit, func(context.Context, string) (gitread.State, error) { return c.git, c.gitE })
		swap(t, &proc.StartOf, func(int) (string, error) {
			if c.start == "gone" || c.start == "" {
				return "", proc.ErrGone
			}
			return c.start, nil
		})
		_ = os.RemoveAll(tg.Dir)
		if c.mkdir {
			if err := os.MkdirAll(tg.Dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		got := machineLife{}.Settled(context.Background(), tg)
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// a second record whose process is gone is no second session
	gone := spec.SessionRead{Record: spec.Session{SessionID: "s0", PID: 41, Cwd: tg.Dir, ProcStart: "then"}}
	swap(t, &listSessions, func(context.Context, paths.Dirs) ([]spec.SessionRead, []string, error) {
		return []spec.SessionRead{gone, mine}, nil, nil
	})
	swap(t, &proc.StartOf, func(pid int) (string, error) {
		if pid == 41 {
			return "", proc.ErrGone
		}
		return "then", nil
	})
	if got := (machineLife{}).Settled(context.Background(), tg); !got.Running {
		t.Errorf("a gone record beside a running one: %+v, want running", got)
	}
	swap(t, &listSessions, func(context.Context, paths.Dirs) ([]spec.SessionRead, []string, error) {
		return []spec.SessionRead{mine}, nil, nil
	})
	swap(t, &proc.StartOf, func(int) (string, error) { return "", errors.New("ps failed") })
	if got := (machineLife{}).Settled(context.Background(), tg); got.Unread == "" {
		t.Errorf("a process that could not be read: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("XDG_STATE_HOME"), "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bindings.Of(envDirs(t).State).Break(errors.New("the binding's row could not be read"))
	if got := (machineLife{}).Settled(context.Background(), tg); !strings.HasPrefix(got.Unread, "its binding could not be read") {
		t.Errorf("a torn binding: %+v", got)
	}
	if !strings.HasPrefix(sessionLine(envDirs(t), f, "builder"), "its session, which could not be read") {
		t.Errorf("sessionLine: %s", sessionLine(envDirs(t), f, "builder"))
	}
	for _, err := range []error{machineLife{}.StandDown(context.Background(), tg), machineLife{}.Start(context.Background(), tg, true)} {
		if err == nil || !strings.Contains(err.Error(), "could not be read") {
			t.Errorf("a roster that is not there: %v", err)
		}
	}
}

// The person's own clone, as machine.toml's [clones] names it, is
// never an agent's folder, wherever it is: adopt refuses a session there as
// it refuses one in a main clone under the home, even with --dir.
//
// What it costs when this fails: an agent works in the clone its own and
// every other agent's worktree hangs off, on its default branch.
func TestAdoptRefusesThePersonsClone(t *testing.T) {
	clone := t.TempDir()
	f := &formation.Formation{Project: "acme", Home: t.TempDir(), Clones: map[string]string{"me/acme": clone}}
	for _, dir := range []bool{false, true} {
		got, why := adoptDir(f, AdoptOptions{As: "builder", Dir: dir}, clone)
		if got != "" || !strings.Contains(why, "your clone of me/acme, which no agent works in") {
			t.Errorf("--dir %v: %q, %q", dir, got, why)
		}
	}
	if got, why := adoptDir(f, AdoptOptions{As: "builder", Dir: true}, t.TempDir()); why != "" || got == "" {
		t.Errorf("a folder elsewhere with --dir: %q, %q", got, why)
	}
}
