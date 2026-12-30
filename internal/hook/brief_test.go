package hook

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/brief"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Every role's brief in every phase is a golden file: who it is, the
// chain, the ladder, its folder, the phase and what it allows, its log and
// NOW line, how to message, and each level's instructions.
//
// What it costs when this fails: an agent wakes at 02:00 not knowing whom
// it answers to, that it may not ask a person, or where it left off.
func TestGoldenBriefs(t *testing.T) {
	for _, agent := range []string{"hub", "shop-lead", "builder-2", "e2e"} {
		for _, ph := range []string{"building", "night", "paused", "unread"} {
			x := newFixture(t, agent, ph)
			p, err := x.d.Load("acme")
			if err != nil {
				t.Fatal(err)
			}
			got := Brief(context.Background(), p, agent, x.d)
			if got == "" || utf8.RuneCountInString(got) > brief.Max {
				t.Fatalf("%s in %s: %d characters", agent, ph, utf8.RuneCountInString(got))
			}
			golden(t, "brief-"+agent+"-"+ph+".txt", got)
		}
	}
}

// A project that did not load, its config refused, gets no brief: the
// hook fails open and says nothing (R9), never a panic.
func TestTheBriefOfAProjectThatDidNotLoadIsEmpty(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "night")
	if got := Brief(context.Background(), nil, "builder-2", x.d); got != "" {
		t.Errorf("a project that did not load briefed %q", got)
	}
	if got := Brief(context.Background(), &Project{}, "builder-2", x.d); got != "" {
		t.Errorf("a project with no tree briefed %q", got)
	}
}

// The parts that matter, said outright: the ladder for everyone, the
// unattended refusal for all but the hub, the hold for a held builder, and
// the contract version the hook compares a launch's against.
func TestTheBriefSaysTheLadderTheChainAndThePhase(t *testing.T) {
	x := newFixture(t, "builder-2", "night")
	p, err := x.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	b := Brief(context.Background(), p, "builder-2", x.d)
	for _, want := range []string{
		"contract         " + strconv.Itoa(brief.Contract) + "\n",
		"chain            builder-2 -> shop-lead -> hub -> operator",
		"the ladder       " + brief.Ladder,
		"questions        AskUserQuestion is refused in this phase. " + brief.Unattended,
		"phase            night, since 2026-10-20 (acme-14): the fleet runs unattended until 07:00",
		"folder           You work in " + filepath.FromSlash("/data/skein/acme/agents/builder-2") + " (branch skein/builder-2).",
		"Work only here.",
		"left off         NOW (builder-2): ticket #41 gated at 3f2a9c1, review asked of shop-lead  (docs/runs/shop/2026-10-21.md:2)",
		"Past 4 to one agent in 10 minutes, the rest wait in its inbox; the 31st is refused.",
		"Your inbound messages are held",
		"--- machine instructions: ",
		"--- agent instructions: agents/builder-2.md",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief lacks %q:\n%s", want, b)
		}
	}
	if i, j := strings.Index(b, "machine instructions"), strings.Index(b, "agent instructions"); i < 0 || j < i {
		t.Error("the instructions are not general first")
	}
	hub := newFixture(t, "hub", "night")
	p, _ = hub.d.Load("acme")
	if b := Brief(context.Background(), p, "hub", hub.d); strings.Contains(b, "AskUserQuestion is refused") {
		t.Error("the hub, which ask names, was told it may not ask")
	}
	if b := Brief(context.Background(), p, "nobody", hub.d); b != "" {
		t.Errorf("an agent the roster lacks was briefed:\n%s", b)
	}
}

// The brief stays under Claude's cap however long the instructions are,
// keeps its fixed lines whole, and says what it cut and where to read it
// (T-131).
//
// What it costs when this fails: past 10,000 characters Claude passes a
// file path and a 2,000-character preview, and the agent never reads its
// ladder line.
func TestALongBriefIsCutAtTheInstructionsAndSaysWhere(t *testing.T) {
	in := brief.Input{Agent: "builder-2", Kind: "builder", Chain: []string{"shop-lead", "hub", "operator"}, MayAsk: true, Lead: "shop-lead",
		Instructions: []brief.Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: "short\n"},
			{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: strings.Repeat("é long line of rules\n", 900)},
			{Level: "agent", Path: "agents/builder-2.md", File: "/f/agents/builder-2.md", Text: "never shown"},
		}}
	got := brief.Render(in)
	if n := utf8.RuneCountInString(got); n > brief.Max || n < brief.Max-200 {
		t.Errorf("%d characters", n)
	}
	for _, want := range []string{"the ladder", "--- machine instructions: machine.md\nshort", "[cut: the rest of kinds/builder.md and 1 more instruction files; read /f/kinds/builder.md]"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q", want)
		}
	}
	if strings.Contains(got, "never shown") {
		t.Error("a file after the cut was shown")
	}
	in.Instructions = in.Instructions[1:2]
	if got := brief.Render(in); !strings.Contains(got, "more characters of kinds/builder.md; read /f/kinds/builder.md]") {
		t.Errorf("the last file's cut:\n%s", got[len(got)-200:])
	}
	in.Summary = strings.Repeat("x", brief.Max)
	if n := utf8.RuneCountInString(brief.Render(in)); n > brief.Max {
		t.Errorf("fixed lines past the cap: %d", n)
	}
}

// SessionStart writes the binding with the start's config hash, records
// session.start with it, and prints one JSON line: the brief as
// additionalContext and the inbox in watchPaths (D29, D7).
func TestSessionStartBindsRecordsAndBriefs(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	if code := x.run("SessionStart", "", `{"session_id":"s1","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup","model":"sonnet"}`); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(x.bindings) != 1 || x.bindings[0].Config != "3f2a9c1d0e4b" || x.bindings[0].SessionID != "s1" {
		t.Errorf("%+v", x.bindings)
	}
	if len(x.events) != 1 || x.events[0].Kind != "session.start" || x.events[0].Str("config") != "3f2a9c1d0e4b" || x.events[0].Str("model") != "sonnet" {
		t.Errorf("%+v", x.events)
	}
	var o sessionStartOut
	if err := json.Unmarshal(x.out.Bytes(), &o); err != nil || !strings.Contains(o.HookSpecificOutput.AdditionalContext, "you are          builder-2") ||
		len(o.HookSpecificOutput.WatchPaths) != 1 || !strings.HasSuffix(filepath.ToSlash(o.HookSpecificOutput.WatchPaths[0]), "agents/builder-2/wake") {
		t.Errorf("%v %s", err, x.out.String())
	}
	x.loadErr = errAny
	x.out.Reset()
	if code := x.run("SessionStart", "", `{}`); code != 0 {
		t.Errorf("an unreadable project: exit %d, %q", code, x.out.String())
	}
	// briefed that the roster is unread, and the inbox is still watched (#290, B-561)
	o = sessionStartOut{}
	if err := json.Unmarshal(x.out.Bytes(), &o); err != nil || !strings.HasPrefix(o.HookSpecificOutput.AdditionalContext, "roster          ") ||
		len(o.HookSpecificOutput.WatchPaths) != 1 || !strings.HasSuffix(filepath.ToSlash(o.HookSpecificOutput.WatchPaths[0]), "agents/builder-2/wake") {
		t.Errorf("an unreadable project: %v %q", err, x.out.String())
	}
	x.d.Env.InstanceOf = "reviewer"
	x.bindings = nil
	x.run("SessionStart", "", `{}`)
	if len(x.bindings) != 0 {
		t.Error("an instance wrote a roster agent's binding")
	}
}

// B-461: a session adopted as the hub keeps its binding while its process
// runs. A second process that resumes its conversation as the same agent
// (the watch did, in the live trial) writes no binding over it; once the
// adopted process has ended, a start through skein takes the agent over.
//
// What it costs when this fails: the hub's adoption is lost to a resume
// skein ran in error, and the next round reads the hub as skein's own.
func TestAnAdoptedSessionKeepsItsBindingWhileItRuns(t *testing.T) {
	was := proc.StartOf
	t.Cleanup(func() { proc.StartOf = was })
	ends := "Tue Oct 21 09:00:00 2026"
	proc.StartOf = func(pid int) (string, error) {
		if pid == 4242 {
			return ends, nil
		}
		return "", proc.ErrGone
	}
	x := newFixture(t, "hub", "building")
	pid := 4242
	adopted := state.Binding{Project: "acme", Agent: "hub", SessionID: "8e849c56", PID: &pid, PIDStart: "Tue Oct 21 09:00:00 2026", Source: state.SourceAdopt}
	x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) { return adopted, nil }
	x.d.Env.PID = 5151
	resume := `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"resume"}`
	x.run("SessionStart", "", resume)
	if len(x.bindings) != 0 {
		t.Errorf("a resume in another process took the adopted hub's binding: %+v", x.bindings)
	}
	if len(x.events) != 1 || !strings.Contains(x.events[0].Str("binding"), "imported session 8e849c56 still runs") {
		t.Errorf("the start does not say the binding was kept: %+v", x.events)
	}
	x.d.Env.PID = 4242
	x.run("SessionStart", "", resume)
	if len(x.bindings) != 1 {
		t.Errorf("the adopted process itself could not bind: %+v", x.bindings)
	}
	x.bindings, x.d.Env.PID, ends = nil, 5151, "Tue Oct 21 17:00:00 2026"
	x.run("SessionStart", "", resume)
	if len(x.bindings) != 1 || x.bindings[0].Source != "resume" {
		t.Errorf("an adoption whose process ended held the agent: %+v", x.bindings)
	}
	adopted.Source = "startup"
	x.bindings, ends = nil, "Tue Oct 21 09:00:00 2026"
	x.run("SessionStart", "", resume)
	if len(x.bindings) != 1 {
		t.Errorf("a binding adopt did not write held the agent: %+v", x.bindings)
	}
}

// B-494. A session adopt --closed bound resumes by its transcript's path
// on every start, not only the first: SessionStart keeps the path binding
// while the session id is the same, and takes the session's own once the
// id changes (a /clear).
//
// What it costs when this fails: the second start resumes by id, which
// looks in the active home only, and an agent moved from another home or
// folder starts fresh, its adopted history lost.
func TestAClosedAdoptionKeepsItsPathAcrossStarts(t *testing.T) {
	x := newFixture(t, "hub", "building")
	was := state.Binding{Project: "acme", Agent: "hub", SessionID: "8e849c56", Transcript: "/old/home/projects/-gone/8e849c56.jsonl", Source: bound.SourceAdoptClosed}
	x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) { return was, nil }
	for i := 0; i < 2; i++ {
		x.bindings = nil
		x.run("SessionStart", "", `{"session_id":"8e849c56","transcript_path":"/new/home/projects/-here/8e849c56.jsonl","cwd":"/w","source":"resume"}`)
		if len(x.bindings) != 1 || x.bindings[0].Source != bound.SourceAdoptClosed || x.bindings[0].Transcript != was.Transcript {
			t.Fatalf("start %d lost the path: %+v", i+1, x.bindings)
		}
		was = x.bindings[0]
	}
	x.bindings = nil
	x.run("SessionStart", "", `{"session_id":"11111111","transcript_path":"/new/home/projects/-here/11111111.jsonl","cwd":"/w","source":"clear"}`)
	if len(x.bindings) != 1 || x.bindings[0].Source != "clear" || x.bindings[0].Transcript != "/new/home/projects/-here/11111111.jsonl" {
		t.Errorf("a new session id kept the old path: %+v", x.bindings)
	}
}

// Two teams keep their run logs in two repos, each its lead's: every
// agent's brief carries its own team's NOW line and names that repo, and
// the fleet's [runs] is not read for them (G-141).
//
// What it costs when this fails: on the real five-team roster no agent's
// brief carried a run log, so every one of them started its ticket again.
func TestEachTeamsBriefReadsItsOwnRepo(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("testdata/acme/skein.toml")
	if err != nil {
		t.Fatal(err)
	}
	roster := strings.Replace(string(b), "lead  = \"shop-lead\"\n", "lead  = \"shop-lead\"\nruns  = { repo = \"acme/shop\" }\n\n[teams.core]\nshare = 0.25\nruns  = { repo = \"acme/core\", dir = \"logs\" }\n", 1)
	roster = strings.Replace(roster, "hub       = { kind = \"lead\",", "hub       = { kind = \"lead\", team = \"core\",", 1)
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	byRepo := map[string]runlog.Fake{
		"acme/hq":   {Logs: map[string]string{"docs/runs/2026-10-21.md": "- NOW (hub): the fleet's line\n- NOW (builder-2): the fleet's line\n"}},
		"acme/shop": {Repo: "acme/shop", Logs: map[string]string{"docs/runs/2026-10-20.md": "- NOW (builder-2): older\n", "docs/runs/2026-10-21.md": "- NOW (builder-2): shop#41 at 3f2a9c1\n"}},
		"acme/core": {Repo: "acme/core", Logs: map[string]string{"logs/2026-10-21.md": "# Run log\n- NOW (hub): acme#12, the leads have their queues\n"}},
	}
	x := newFixture(t, "builder-2", "building")
	x.d.Load = func(string) (*Project, error) {
		tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
		if err != nil {
			return nil, err
		}
		return &Project{Tree: tr}, nil
	}
	x.d.Runs = func(_ *domainroster.Formation, r domainroster.Runs) (runlog.Source, error) {
		return byRepo[r.Repo], nil
	}
	p, err := x.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	for agent, want := range map[string][]string{
		"builder-2": {"NOW (builder-2): shop#41 at 3f2a9c1  (docs/runs/2026-10-21.md:1)", "acme/shop on its default branch"},
		"hub":       {"NOW (hub): acme#12, the leads have their queues  (logs/2026-10-21.md:2)", "acme/core on its default branch"},
	} {
		in, ok := Gather(context.Background(), p, agent, x.d)
		got := in.Now + " | " + in.LogWhere + " | " + in.Log + " | " + in.LogErr
		if !ok || in.Now != want[0] || in.LogWhere != want[1] || in.LogErr != "" {
			t.Errorf("%s: %s, want %s", agent, got, strings.Join(want, " | "))
		}
		if b := Brief(context.Background(), p, agent, x.d); !strings.Contains(b, want[0]) || strings.Contains(b, "the fleet's line") {
			t.Errorf("%s's brief:\n%s", agent, b)
		}
	}
}

// The brief names an agent's add_dirs as the launch passed them to
// --add-dir: ~/ is the person's home and a relative entry is under the
// project's home (B-224).
//
// What it costs when this fails: the brief tells the agent it may edit
// repos/me/docs, a folder its worktree doesn't hold.
func TestTheBriefNamesTheAddDirsTheLaunchPassed(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agents", "builder-2.toml"), []byte("add_dirs = [\"repos/me/docs\", \"~/notes\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	person := t.TempDir()
	x := newFixture(t, "builder-2", "building")
	x.d.Dirs.Home = person
	x.d.Load = func(string) (*Project, error) {
		tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
		if err != nil {
			return nil, err
		}
		return &Project{Tree: tr}, nil
	}
	p, err := x.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	want := "You may also read and edit: " + filepath.Join("/data", "skein", "acme", "repos", "me", "docs") + ", " + filepath.Join(person, "notes") + "."
	if b := Brief(context.Background(), p, "builder-2", x.d); !strings.Contains(b, want) {
		t.Errorf("the brief lacks %q:\n%s", want, b)
	}
}

// staleLogs lists its files with a *runlog.Stale beside them, as a clone
// whose fetch failed does.
type staleLogs struct{ runlog.Fake }

func (s staleLogs) Files(ctx context.Context) ([]string, error) {
	files, err := s.Fake.Files(ctx)
	if err != nil {
		return nil, err
	}
	return files, &runlog.Stale{Err: errors.New("the remote is slow to read"), Last: time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)}
}

// B-524: a run log read from a clone whose fetch failed still reaches the
// brief, with the NOW line and a note of how old it is and why.
//
// What it costs when this fails: on a loaded machine every brief at a
// restart carries no run log and no NOW line, and every agent starts its
// ticket again.
func TestABriefReadsAStaleRunLogAndSaysSo(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Runs = func(*domainroster.Formation, domainroster.Runs) (runlog.Source, error) {
		return staleLogs{runlog.Fake{Logs: map[string]string{"docs/runs/2026-10-21.md": "- NOW (builder-2): shop#41 at 3f2a9c1\n"}}}, nil
	}
	p, err := x.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	in, ok := Gather(context.Background(), p, "builder-2", x.d)
	if !ok || in.LogErr != "" || !strings.HasPrefix(in.Now, "NOW (builder-2): shop#41") {
		t.Fatalf("the stale log was dropped: %+v", in)
	}
	if b := Brief(context.Background(), p, "builder-2", x.d); !strings.Contains(b, "run log as of 2026-10-22 09:00Z; the fetch just failed: the remote is slow to read") {
		t.Errorf("the brief does not say it:\n%s", b)
	}
}

// #334: a clone whose last fetch failed is in the brief, with the lock it
// stopped on, so the agent knows the roster and phase it read may be old.
//
// What it costs when this fails: a clone stuck on a left lock feeds a fleet
// a two-day-old roster and nobody is told.
func TestABriefSaysAPhaseCloneCannotFetch(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	p, err := x.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	f := p.Tree.Formation
	clone := t.TempDir()
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.Clones = map[string]string{f.Phase.Repo: clone}
	if b := Brief(context.Background(), p, "builder-2", x.d); strings.Contains(b, "not synced") {
		t.Fatalf("a clone that fetches is said not to:\n%s", b)
	}
	lock := filepath.Join(clone, ".git", "refs", "remotes", "origin", "main.lock")
	gitread.RecordFetch(clone, errors.New("git fetch: error: Unable to create '"+lock+"': File exists."), time.Now())
	b := Brief(context.Background(), p, "builder-2", x.d)
	if !strings.Contains(b, "not synced") || !strings.Contains(b, lock+" is a lock skein did not take") {
		t.Errorf("the brief does not say the clone cannot fetch:\n%s", b)
	}
}

// G-624: the binding says which home and account the session runs on and
// whether a command chose it, from the launch's environment, and a /clear
// writes the same again.
//
// What it costs when this fails: a change of licence can't be seen, or a
// command's override is forgotten at the first /clear.
func TestSessionStartBindsTheAccountAndAClearKeepsIt(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Env = EnvFrom(func(k string) string {
		return map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2", "SKEIN_HOME": "work", "SKEIN_ACCOUNT": "work", "SKEIN_ACCOUNT_BY": "command"}[k]
	})
	x.run("SessionStart", "", `{"session_id":"s1","cwd":"/w","source":"startup"}`)
	x.run("SessionStart", "", `{"session_id":"s2","cwd":"/w","source":"clear"}`)
	if len(x.bindings) != 2 {
		t.Fatalf("%+v", x.bindings)
	}
	for _, b := range x.bindings {
		if b.Home != "work" || b.Account != "work" || b.AccountBy != "command" {
			t.Errorf("%+v", b)
		}
	}
}
