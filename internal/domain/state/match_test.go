package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// whole is p as this system names a folder in full: with a drive before it
// on Windows, and as it is elsewhere.
func whole(t *testing.T, p string) string {
	t.Helper()
	w, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// Each way on its own, and the basename never: two folders called
// builder, one this project's and one another's, a Superset folder named by
// its branch and found by its binding, and a folder reached through a link,
// as /tmp is /private/tmp on macOS.
//
// What it costs when this fails: two projects claim each other's agents, or
// a Superset agent never matches at all.
func TestASessionFindsItsAgentInD13sOrder(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real", "x")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Join(dir, "real"), link); err != nil {
		t.Fatal(err)
	}
	for _, l := range [][2]string{{"loop2", "loop1"}, {"loop1", "loop2"}} {
		if err := os.Symlink(filepath.Join(dir, l[0]), filepath.Join(dir, l[1])); err != nil {
			t.Fatal(err)
		}
	}
	looped := filepath.Join(dir, "loop1", "x")
	pid := 7
	cands := []contract.Candidate{
		{Agent: "looped", Dir: looped},
		{Agent: "builder", Dir: whole(t, "/h/acme/agents/builder")},
		{Agent: "lead", Dir: whole(t, "/h/acme/agents/lead"), Binding: &Binding{SessionID: "s-lead"}},
		{Agent: "scout", Dir: filepath.Join(link, "x")},
		{Agent: "hub", Dir: whole(t, "/h/acme/agents/hub"), MintedID: "s-hub"},
		{Agent: "pinned", Binding: &Binding{PID: &pid, PIDStart: "Mon  1"}},
	}
	for _, c := range []struct {
		name string
		r    spec.Session
		env  string
		want string
		how  How
	}{
		{"this project's builder", spec.Session{Cwd: whole(t, "/h/acme/agents/builder")}, "", "builder", ByPath},
		{"another project's builder", spec.Session{Cwd: whole(t, "/h/other/agents/builder")}, "", "", ""},
		{"a superset folder, by binding", spec.Session{Cwd: whole(t, "/w/acme/ticket-7"), SessionID: "s-lead"}, "", "lead", ByBinding},
		{"through a link", spec.Session{Cwd: target}, "", "scout", ByPath},
		{"the minted id", spec.Session{Cwd: whole(t, "/elsewhere"), SessionID: "s-hub"}, "", "hub", ByMinted},
		{"the environment first", spec.Session{Cwd: whole(t, "/h/acme/agents/builder"), SessionID: "s-hub"}, "lead", "lead", ByEnv},
		{"the bound pid and its start", spec.Session{PID: 7, ProcStart: "Mon 1"}, "", "pinned", ByBinding},
		{"the bound pid, started again", spec.Session{PID: 7, ProcStart: "Tue 2"}, "", "", ""},
		{"nothing to go on", spec.Session{}, "", "", ""},
		{"a folder that can't be resolved, never matched by its spelling", spec.Session{Cwd: looped}, "", "", ""},
	} {
		got, how := Match(spec.SessionRead{Record: c.r}, c.env, cands, nil)
		if got != c.want || how != c.how {
			t.Errorf("%s: %q by %q, want %q by %q", c.name, got, how, c.want, c.how)
		}
	}
}

// A record matched by the binding, the minted id or SKEIN_AGENT wins
// its agent outright: another session in the same folder is nobody's, and
// is listed and left alone. The folder is the fallback for an agent nothing
// stronger matched, and two sessions there with nothing stronger stay two,
// which the readers call unknown.
//
// What it costs when this fails: a hub adopted by its session id reads
// "2 sessions match this agent" beside an unrelated session in its folder,
// unknown, and the plan starts a second hub.
func TestABoundSessionWinsItsAgentOverTheFolder(t *testing.T) {
	cands := []contract.Candidate{
		{Agent: "hub", Dir: whole(t, "/h/fleet"), Binding: &Binding{SessionID: "s-hub"}},
		{Agent: "lead", Dir: whole(t, "/h/lead"), MintedID: "s-lead"},
		{Agent: "scout", Dir: whole(t, "/h/scout")},
	}
	reads := []spec.SessionRead{
		{Record: spec.Session{Cwd: whole(t, "/h/fleet"), SessionID: "s-other"}},
		{Record: spec.Session{Cwd: whole(t, "/h/fleet"), SessionID: "s-hub"}},
		{Record: spec.Session{Cwd: whole(t, "/h/lead"), SessionID: "s-lead"}},
		{Record: spec.Session{Cwd: whole(t, "/h/lead"), SessionID: "s-hand"}},
		{Record: spec.Session{Cwd: whole(t, "/h/scout"), SessionID: "s-1"}},
		{Record: spec.Session{Cwd: whole(t, "/h/scout"), SessionID: "s-2"}},
		{Record: spec.Session{Cwd: whole(t, "/h/x"), SessionID: "s-env"}},
	}
	env := func(rd spec.SessionRead) string {
		if rd.Record.SessionID == "s-env" {
			return "scout"
		}
		return ""
	}
	ids := func(rds []spec.SessionRead) string {
		var out []string
		for _, rd := range rds {
			out = append(out, rd.Record.SessionID)
		}
		return strings.Join(out, ",")
	}
	mine, none := Assign(reads, nil, cands, nil)
	for agent, want := range map[string]string{"hub": "s-hub", "lead": "s-lead", "scout": "s-1,s-2"} {
		if got := ids(mine[agent]); got != want {
			t.Errorf("%s has %q, want %q", agent, got, want)
		}
	}
	if got := ids(none); got != "s-other,s-hand,s-env" {
		t.Errorf("nobody's: %q", got)
	}
	mine, none = Assign(reads, env, cands, nil)
	if got := ids(mine["scout"]); got != "s-env" {
		t.Errorf("scout by SKEIN_AGENT has %q, want s-env alone", got)
	}
	if got := ids(none); got != "s-other,s-hand,s-1,s-2" {
		t.Errorf("nobody's, with SKEIN_AGENT: %q", got)
	}
}

// Within takes a folder it can't resolve as within, so a stop names a
// session there and never closes it, and status lists it rather than hide
// it as another project's.
func TestWithinTakesAFolderItCantResolveAsWithin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, l := range [][2]string{{"loop2", "loop1"}, {"loop1", "loop2"}} {
		if err := os.Symlink(filepath.Join(dir, l[0]), filepath.Join(dir, l[1])); err != nil {
			t.Fatal(err)
		}
	}
	if !Within(filepath.Join(dir, "loop1", "x"), whole(t, "/h/acme"), nil) {
		t.Error("an unresolvable folder was read as outside")
	}
	if Within(whole(t, "/h/other/x"), whole(t, "/h/acme"), nil) {
		t.Error("another folder was read as within")
	}
}

// A relative folder is the caller's to make absolute: the matcher never
// reads it against the process's working folder, which is the Engine's or
// a command's and not the session's. It matches no agent, and Within takes
// it as within, as any folder it can't resolve.
//
// What it costs when this fails: a session is claimed by whichever agent's
// folder the reading process happens to stand in, and status hides it as
// another project's.
func TestARelativeFolderIsNeverReadAgainstTheWorkingFolder(t *testing.T) {
	t.Parallel()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cands := []contract.Candidate{{Agent: "builder", Dir: filepath.Join(wd, "builder")}}
	if got, how := Match(spec.SessionRead{Record: spec.Session{Cwd: "builder"}}, "", cands, nil); got != "" {
		t.Errorf("a relative folder matched %q by %q against the working folder", got, how)
	}
	if !Within("builder", "/h/acme", nil) {
		t.Error("a relative folder was resolved and read as outside")
	}
}

// A folder that may be an agent's in another letter case, or by the short name
// Windows keeps beside a long one, is the file system's to settle, which is
// asked of nothing else: only its yes makes the session the agent's, and what
// it can't settle is within the folder, so a delete keeps it, and unread as a
// start launches. A folder below is never the agent's own.
//
// What it costs when this fails: a session written c: for C: is no agent's and
// a second one starts beside it; or, where case is kept, a stranger's session
// is taken for the agent's.
func TestAnotherSpellingIsTheFileSystemsToSettle(t *testing.T) {
	t.Parallel()
	agents := filepath.Join(isolate.TempDir(t), "agents") // not made, so every name keeps its spelling
	dir := filepath.Join(agents, "builder")
	cands := []contract.Candidate{{Agent: "hub", Dir: filepath.Join(agents, "hub")}, {Agent: "builder", Dir: dir}}
	runs := func(int, string) spec.Tri { return spec.Yes }
	for _, c := range []struct {
		name, cwd string
		same      spec.Tri
		asked     bool
		agent     string
		inside    spec.Tri
		running   int // the holders a launch finds, -1 for unread
	}{
		{"as written", dir, spec.No, false, "builder", spec.Yes, 1},
		{"another case, one folder", filepath.Join(agents, "BUILDER"), spec.Yes, true, "builder", spec.Yes, 1},
		{"another case, two folders", filepath.Join(agents, "BUILDER"), spec.No, true, "", spec.No, 0},
		{"another case, unread", filepath.Join(agents, "BUILDER"), spec.Unread, true, "", spec.Unread, -1},
		{"below", filepath.Join(dir, "docs"), spec.No, false, "", spec.Yes, 0},
		{"below, in another case", filepath.Join(agents, "BUILDER", "docs"), spec.Yes, true, "", spec.Yes, 0},
		{"a short name, one folder", filepath.Join(agents, "BUILDE~1"), spec.Yes, true, "builder", spec.Yes, 1},
		{"a short name, another's", filepath.Join(agents, "BUILDE~2"), spec.No, true, "", spec.No, 0},
		{"a short name, unread", filepath.Join(agents, "BUILDE~1"), spec.Unread, true, "", spec.Unread, -1},
		{"below, by a short name", filepath.Join(agents, "BUILDE~1", "docs"), spec.Yes, true, "", spec.Yes, 0},
		{"a tilde and no number", filepath.Join(agents, "builde~x"), spec.Yes, false, "", spec.No, 0},
		{"longer than a short name", filepath.Join(agents, "builder-2~1"), spec.Yes, false, "", spec.No, 0},
		{"a name it begins", filepath.Join(agents, "builder-2"), spec.Yes, false, "", spec.No, 0},
		{"above", agents, spec.Yes, false, "", spec.No, 0},
	} {
		asked := false
		same := func(a, b string) spec.Tri {
			asked = true
			if filepath.Base(a) == "hub" || filepath.Base(b) == "hub" {
				return spec.No // no spelling here is the hub's folder
			}
			return c.same
		}
		rd := spec.SessionRead{Record: spec.Session{PID: 7, Name: "builder", Cwd: c.cwd}}
		if got, _ := Match(rd, "", cands, same); got != c.agent {
			t.Errorf("%s: matched %q, want %q", c.name, got, c.agent)
		}
		if got := Inside(c.cwd, dir, same); got != c.inside || Within(c.cwd, dir, same) != (c.inside != spec.No) {
			t.Errorf("%s: inside %v, want %v", c.name, got, c.inside)
		}
		hs, unread := Running([]spec.SessionRead{rd}, nil, Seat{Name: "builder", Dir: dir}, runs, same)
		if len(hs) != max(c.running, 0) || (len(unread) == 1) != (c.running < 0) {
			t.Errorf("%s: a launch finds %+v, unread %v", c.name, hs, unread)
		}
		if asked != c.asked {
			t.Errorf("%s: the file system was asked: %v, want %v", c.name, asked, c.asked)
		}
	}
	if got, _ := Match(spec.SessionRead{Record: spec.Session{Cwd: filepath.Join(agents, "BUILDER")}}, "", cands, nil); got != "" {
		t.Errorf("with no answer wired it matched %q", got)
	}
}

// Everything is within a file system's root.
//
// What it costs when this fails: an agent whose folder is a drive's root has
// its files taken from under every session on it.
func TestEveryFolderIsInsideItsRoot(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	root := dir
	for up := filepath.Dir(root); up != root; up = filepath.Dir(root) {
		root = up
	}
	for _, p := range []string{root, dir} {
		if got := Inside(p, root, nil); got != spec.Yes {
			t.Errorf("%s inside %s: %v", p, root, got)
		}
	}
}
