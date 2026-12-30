package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// errNotBuilt is a stand-down that refuses, as one over unsaved work does.
var errNotBuilt = errors.New("skein agent stop refused (old words, kept for the tests)")

// fakeLife is a Lifecycle that runs nothing: each agent's Settle before
// and after its stand-down, and every call recorded.
type fakeLife struct {
	before, after map[string]Settle
	standDown     error
	start         error
	stood         map[string]bool
	calls         []string
}

func (f *fakeLife) Settled(_ context.Context, t Target) Settle {
	if f.stood[t.Agent.Name] {
		return f.after[t.Agent.Name]
	}
	return f.before[t.Agent.Name]
}

func (f *fakeLife) StandDown(_ context.Context, t Target) error {
	held := ""
	if t.Hold {
		held = " held"
	}
	f.calls = append(f.calls, "stand down "+t.Agent.Name+held)
	if f.standDown != nil {
		return f.standDown
	}
	if f.stood == nil {
		f.stood = map[string]bool{}
	}
	f.stood[t.Agent.Name] = true
	return nil
}

func (f *fakeLife) Start(_ context.Context, t Target, resume bool) error {
	how := "fresh"
	if resume {
		how = "resume " + t.Session
	}
	f.calls = append(f.calls, "start "+t.Agent.Name+" "+how)
	return f.start
}

// grow is a confined machine and a solo project, with fake as Life. It
// returns the roster and the data folder that holds the worktrees.
func grow(t *testing.T, fake *fakeLife) (string, string) {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	swap(t, &Life, Lifecycle(fake))
	roster := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(roster, []byte(soloRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	return roster, data
}

// hashOf is the agent's config hash as the tree at roster resolves it.
func hashOf(t *testing.T, roster, agent string) string {
	t.Helper()
	tr, err := rostertree.Load(rostertree.Paths{Roster: roster})
	if err != nil {
		t.Fatal(err)
	}
	e, err := tr.Resolve(agent)
	if err != nil {
		t.Fatal(err)
	}
	return e.Hash
}

func bindTo(t *testing.T, project, agent, session string) {
	t.Helper()
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: project, Agent: agent, SessionID: session, At: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
}

const session1 = "11111111-1111-4111-8111-111111111111"

// team turns the solo agent into a member of a new team under a
// lead of the starter kind: a dry run first that writes nothing, then
// the team, the lead's line and kinds/lead.toml. The agent keeps its name,
// its worktree, its session and its config hash, so nothing restarts.
//
// What it costs when this fails: promoting a POC changes the agent that
// was there, restarts it for nothing, or a dry run writes.
func TestGoldenTeamPromotesTheSoloAgentAndKeepsItsConfig(t *testing.T) {
	fake := &fakeLife{}
	roster, _ := grow(t, fake)
	bindTo(t, "tidy", "builder", session1)
	before := hashOf(t, roster, "builder")

	dryRun(t, true)
	out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "core"}) })
	if b, _ := os.ReadFile(roster); code != 0 || string(b) != soloRoster {
		t.Fatalf("a dry run wrote, or failed (exit %d):\n%s", code, out)
	}
	golden(t, "team-dry-run.txt", slashed(out, envDirs(t).Data, "<data>/skein"))
	says(t, "team", out, "keeps its name", "its session 11111111", "config "+before+" unchanged")

	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "core"}) }); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, _ := os.ReadFile(roster)
	golden(t, "team-skein.toml", string(b))
	if _, err := os.Stat(filepath.Join(filepath.Dir(roster), "kinds", "lead.toml")); err != nil {
		t.Errorf("kinds/lead.toml: %v", err)
	}
	if after := hashOf(t, roster, "builder"); after != before {
		t.Errorf("promoting changed builder's config: %s to %s", before, after)
	}
	if len(fake.calls) != 0 {
		t.Errorf("a promote that changes no config moved a session: %v", fake.calls)
	}
	if bd, err := bound.Read(t.Context(), envDirs(t), "tidy", "builder"); err != nil || bd.SessionID != session1 {
		t.Errorf("builder's binding: %+v %v", bd, err)
	}
}

// What team refuses, each with its reason, ending usage.
//
// What it costs when this fails: team promotes an agent it cannot, and gives no reason.
func TestTeamRefusesWhatItCannotPromote(t *testing.T) {
	roster, _ := grow(t, &fakeLife{})
	dryRun(t, true)
	for _, c := range []struct {
		o    TeamOptions
		want string
	}{
		{TeamOptions{Team: "Core"}, "is not a team's name"},
		{TeamOptions{Team: "core", Share: 2}, "--share 2 is not above 0"},
		{TeamOptions{Team: "core", Cap: -1}, "a cap is at least 1"},
		{TeamOptions{Team: "core", Lead: "builder"}, "--lead names the new lead"},
	} {
		c.o.File = roster
		out, code := capture(t, func() int { return Team(t.Context(), c.o) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, c.want) {
			t.Errorf("%+v: exit %d, want %q:\n%s", c.o, code, c.want, out)
		}
	}
	out, code := capture(t, func() int {
		return Team(t.Context(), TeamOptions{File: roster, Team: "core", Lead: "boss", Share: 0.5, Cap: 2})
	})
	if code != 0 || !strings.Contains(out, "cap in skein.toml  1 → 2") {
		t.Errorf("the dry run: exit %d:\n%s", code, out)
	}
	con.SetDryRun(false)
	if _, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "core"}) }); code != 0 {
		t.Fatal("the promote failed")
	}
	for _, c := range []struct {
		o    TeamOptions
		want string
	}{
		{TeamOptions{Team: "core"}, "[teams.core] is in skein.toml already"},
		{TeamOptions{Team: "core", Lead: "lead-2"}, "lead-2 is not in skein.toml"},
		{TeamOptions{Team: "shop", Lead: "lead-2"}, "every agent is on a team already"},
	} {
		c.o.File = roster
		out, code := capture(t, func() int { return Team(t.Context(), c.o) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, c.want) {
			t.Errorf("%+v: exit %d, want %q:\n%s", c.o, code, c.want, out)
		}
	}
	// An old single-file roster is split first.
	old := filepath.Join(t.TempDir(), "skein.toml")
	b, _ := os.ReadFile("../../app/rostertree/testdata/acme.toml")
	_ = os.WriteFile(old, b, 0o600)
	if out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: old, Team: "x"}) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "write it as an [agents] line first") {
		t.Errorf("old roster: exit %d:\n%s", code, out)
	}
}

// A new cap is a restart-and-resume change: stands
// each running agent down, then starts it on the session it had. One that
// does not run takes the new config at its next start. A stand-down that
// fails leaves the roster written and says who runs an old config.
//
// What it costs when this fails: a running agent is restarted fresh and
// loses its conversation, or keeps running on the old cap unsaid.
func TestTeamWithANewCapRestartsARunningAgentOnItsSession(t *testing.T) {
	fake := &fakeLife{before: map[string]Settle{"builder": {Running: true}}, after: map[string]Settle{"builder": {}}}
	roster, _ := grow(t, fake)
	bindTo(t, "tidy", "builder", session1)
	before := hashOf(t, roster, "builder")
	dryRun(t, false)
	out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "core", Cap: 3}) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	says(t, "team --cap", out, "cap 1 → 3", "restart, resume", "stood down clean")
	if hashOf(t, roster, "builder") == before {
		t.Error("a new cap kept the hash")
	}
	if strings.Join(fake.calls, "; ") != "stand down builder; start builder resume "+session1 {
		t.Errorf("calls: %v", fake.calls)
	}

	for _, c := range []struct {
		name string
		fake *fakeLife
		code int
		want string
	}{
		{"not running", &fakeLife{}, 0, "does not run, so its next start takes the new config"},
		{"unread", &fakeLife{before: map[string]Settle{"builder": {Unread: "home x unread"}}}, ending.Code(ending.Refused), "builder was not restarted: home x unread"},
		{"stand-down fails", &fakeLife{before: map[string]Settle{"builder": {Running: true}}, standDown: errNotBuilt}, ending.Code(ending.Refused), "runs its old config"},
		{"unsettled", &fakeLife{before: map[string]Settle{"builder": {Running: true}}, after: map[string]Settle{"builder": {Unsaved: []string{"1 path not committed: a.go"}}}}, ending.Code(ending.Refused), "is not settled: 1 path not committed: a.go"},
		{"start fails", &fakeLife{before: map[string]Settle{"builder": {Running: true}}, start: errors.New("no tmux")}, ending.Code(ending.Refused), "did not start again: no tmux"},
	} {
		roster, _ := grow(t, c.fake)
		out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "core", Cap: 2}) })
		b, _ := os.ReadFile(roster)
		if code != c.code || !strings.Contains(out, c.want) || !strings.Contains(string(b), "[teams.core]") {
			t.Errorf("%s: exit %d, want %q, roster written %v:\n%s", c.name, code, c.want, strings.Contains(string(b), "[teams.core]"), out)
		}
	}
}

// Taking the lead out of a team of two is a team no more: its table
// goes, the one who stays is solo again, and the roster is the one the
// project started with, byte for byte, its config hash unchanged.
//
// What it costs when this fails: a POC grown to a team can't go back, or
// going back changes the agent that stays.
func TestGoldenRemoveCollapsesATeamOfTwoBackToSolo(t *testing.T) {
	fake := &fakeLife{}
	roster, _ := grow(t, fake)
	before := hashOf(t, roster, "builder")
	dryRun(t, false)
	if _, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "core"}) }); code != 0 {
		t.Fatal("promote")
	}
	con.SetDryRun(true)
	out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: "lead"}) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	golden(t, "remove-dry-run.txt", slashed(out, envDirs(t).Data, "<data>/skein"))
	says(t, "remove", out, "left as they are", "kinds/lead.toml, which no agent is of now")
	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: "lead"}) }); code != 0 || !strings.Contains(out, "removed lead; 1 agent is left in the roster, and builder is solo again") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if b, _ := os.ReadFile(roster); string(b) != soloRoster {
		t.Errorf("back to solo is not the roster it started as:\n%s", b)
	}
	if after := hashOf(t, roster, "builder"); after != before {
		t.Errorf("builder's config: %s to %s", before, after)
	}
}

// remove stands a running agent down first, and refuses while
// anything is not saved, saying what, with the roster as it was. What
// could not be read fails.
//
// A remove's stand-down holds the agent down first, so a running
// watch does not start it again between its close and the roster's write;
// a team's restart does not hold.
//
// What it costs when this fails: downsizing loses an agent's uncommitted
// or unpushed work.
func TestRemoveRefusesUnsavedWorkAndSaysWhat(t *testing.T) {
	dirty := Settle{Unsaved: []string{"2 paths not committed: a.go, b.go", "1 commit on skein/e2e not pushed"}}
	for _, c := range []struct {
		name  string
		fake  *fakeLife
		code  int
		wants []string
		calls string
	}{
		{"dirty", &fakeLife{before: map[string]Settle{"e2e": dirty}}, ending.Code(ending.Refused), []string{"a.go, b.go", "1 commit on skein/e2e not pushed", "has work that is not saved"}, ""},
		{"unread", &fakeLife{before: map[string]Settle{"e2e": {Unread: "work: the config home could not be read"}}}, ending.Code(ending.Failed), []string{"could not tell whether e2e can stand down clean", "work: the config home"}, ""},
		{"stand-down refused", &fakeLife{before: map[string]Settle{"e2e": {Running: true}}, standDown: errNotBuilt}, ending.Code(ending.Refused), []string{"could not stand down", "old words"}, "stand down e2e held"},
		{"dirty after it", &fakeLife{before: map[string]Settle{"e2e": {Running: true}}, after: map[string]Settle{"e2e": dirty}}, ending.Code(ending.Refused), []string{"a.go, b.go"}, "stand down e2e held"},
		{"clean after it", &fakeLife{before: map[string]Settle{"e2e": {Running: true}}, after: map[string]Settle{"e2e": {}}}, 0, []string{"stop", "removed e2e"}, "stand down e2e held"},
	} {
		roster, _ := grow(t, c.fake)
		dryRun(t, false)
		if _, code := capture(t, func() int { return Add(envDirs(t), AddOptions{File: roster, Name: "e2e", Kind: "e2e"}) }); code != 0 {
			t.Fatal("add")
		}
		was, _ := os.ReadFile(roster)
		out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: "e2e"}) })
		now, _ := os.ReadFile(roster)
		if code != c.code || (code != 0) != (string(now) == string(was)) {
			t.Errorf("%s: exit %d, roster unchanged %v:\n%s", c.name, code, string(now) == string(was), out)
		}
		says(t, c.name, out, c.wants...)
		if got := strings.Join(c.fake.calls, "; "); got != c.calls {
			t.Errorf("%s: calls %q", c.name, got)
		}
	}
}

// What remove refuses before it reads anything, ending usage.
//
// What it costs when this fails: remove deletes an agent or kind that other agents depend on, leaving the roster unable to load.
func TestRemoveRefusesWhatWouldBreakTheTree(t *testing.T) {
	roster, _ := grow(t, &fakeLife{})
	dryRun(t, false)
	for _, o := range []TeamOptions{{Team: "core"}} {
		o.File = roster
		if _, code := capture(t, func() int { return Team(t.Context(), o) }); code != 0 {
			t.Fatal("promote")
		}
	}
	for _, o := range []AddOptions{{Name: "e2e", Kind: "e2e", Team: "core"}, {Name: "helper", Kind: "builder", ReportsTo: "e2e"}} {
		o.File = roster
		if _, code := capture(t, func() int { return Add(envDirs(t), o) }); code != 0 {
			t.Fatal("add")
		}
	}
	for _, c := range []struct{ name, want string }{
		{"lead", "lead is team core's lead, and 2 agents stay on it"},
		{"e2e", "helper reports to e2e: give it another reports_to first"},
		{"buildr", "buildr is not an agent in skein.toml. Did you mean builder?"},
	} {
		out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: c.name}) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, want %q:\n%s", c.name, code, c.want, out)
		}
	}
	old := filepath.Join(t.TempDir(), "skein.toml")
	b, _ := os.ReadFile("../../app/rostertree/testdata/acme.toml")
	_ = os.WriteFile(old, b, 0o600)
	if out, code := capture(t, func() int { return Remove(RemoveOptions{File: old, Name: "builder-2"}) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "write it as an [agents] line first") {
		t.Errorf("old roster: exit %d:\n%s", code, out)
	}
}

// add and adopt say "an e2e" and "a builder".
//
// What it costs when this fails: add and adopt say "a e2e" or "an builder".
func TestTheArticleIsTheOneSaid(t *testing.T) {
	t.Parallel()
	if article("e2e") != "an" || article("builder") != "a" || article("") != "a" {
		t.Errorf("%s e2e, %s builder", article("e2e"), article("builder"))
	}
}
