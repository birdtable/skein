package cmd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// byHand has Claude's list name one session a person started by hand, under no
// agent's name, in cwd. The folder is text in the list alone: none is made. It
// answers cwd.
func (p *project) byHand(t *testing.T, cwd string) string {
	t.Helper()
	list := `[{"sessionId":"11111111-1111-4111-8111-111111111111","pid":` + strconv.Itoa(os.Getpid()) + `,"cwd":` + js(cwd) +
		`,"name":"by-hand","kind":"interactive","status":"busy","startedAt":1792500000000}]`
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	return cwd
}

// below and inCapitals are where a session works that is not told as agent's:
// a folder below the agent's, and the agent's own with its name in capitals.
func (p *project) below(agent string) string {
	return filepath.Join(p.home, "agents", agent, "docs")
}

func (p *project) inCapitals(agent string) string {
	return filepath.Join(p.home, "agents", strings.ToUpper(agent))
}

// byShortName is agent's folder by a short name, as Windows keeps one.
func (p *project) byShortName(agent string) string {
	return filepath.Join(p.home, "agents", strings.ToUpper(agent[:min(6, len(agent))])+"~1")
}

// sameFolder answers every other spelling as the file system would, one that
// takes the two for one folder (Yes), one that keeps them apart (No), or one
// that can't be read, so each test reads alike on all of them.
func sameFolder(t *testing.T, as spec.Tri) {
	t.Helper()
	t.Cleanup(spec.RegisterSameFolder(func(string, string) spec.Tri { return as }))
}

// keptFor is the reason agent's files stay for the session byHand lists.
func keptFor(cwd, agent string) string {
	return "session by-hand (pid " + strconv.Itoa(os.Getpid()) + ") runs in " + cwd + ", within " + agent + "'s folder"
}

// oldFile writes path, last changed ten days ago.
func oldFile(t *testing.T, path string) string {
	t.Helper()
	putFile(t, path, "x", 0o600)
	at := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

// addedWorktree is builder's folder as git worktree adds it to the main clone,
// clean and pushed, with *.local ignored.
func (p *project) addedWorktree(t *testing.T) string {
	t.Helper()
	origin, main := filepath.Join(isolate.TempDir(t), "o.git"), filepath.Join(p.home, "repos", "me", "acme")
	dir := filepath.Join(p.home, "agents", "builder")
	git(t, "", "init", "-q", "--bare", "-b", "main", origin)
	git(t, "", "init", "-q", "-b", "main", main)
	git(t, main, "config", "user.name", "t")
	git(t, main, "config", "user.email", "t@example.com")
	putFile(t, filepath.Join(main, ".gitignore"), "*.local\n", 0o600)
	git(t, main, "add", ".gitignore")
	git(t, main, "commit", "-q", "-m", "one")
	git(t, main, "remote", "add", "origin", origin)
	git(t, main, "worktree", "add", "-q", "-b", "builder", dir)
	git(t, dir, "push", "-q", "-u", "origin", "builder")
	return dir
}

// remove refuses while a session that is not the agent's works below its
// folder, or in the folder in a letter case that can't be settled, over a real
// worktree that git reads as clean and pushed: its ignored files are there
// after, the roster is as it was, and the session is not asked to stand down.
// Where the disk keeps the two cases apart it is another folder's session, and
// remove removes.
//
// What it costs when this fails: remove deletes the worktree under a session
// that runs, with every file git ignores in it.
func TestRemoveKeepsAWorktreeInUse(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for _, c := range []struct { //nolint:paralleltest // serial: as above
		name string
		at   func(*project, string) string
		same spec.Tri
		goes bool
	}{
		{"below", (*project).below, spec.Unread, false},
		{"case", (*project).inCapitals, spec.Unread, false},
		{"apart", (*project).inCapitals, spec.No, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, strings.Replace(oneBuilder, "[agents]\n", "[agents]\nother = { kind = \"builder\", repo = \"me/acme\" }\n", 1))
			swap(t, &folderReads, lifecycle.Reads(clones{}))
			swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
			sameFolder(t, c.same)
			ignored := filepath.Join(p.addedWorktree(t), "notes.local")
			putFile(t, ignored, "x", 0o600)
			cwd := p.byHand(t, c.at(p, "builder"))
			before, err := os.ReadFile(p.file)
			if err != nil {
				t.Fatal(err)
			}

			dryRun(t, false)
			out, code := capture(t, func() int { return Remove(RemoveOptions{File: p.file, Name: "builder"}) })
			if c.goes {
				after, err := os.ReadFile(p.file)
				if err != nil || string(after) == string(before) || exists(ignored) || code != ending.Code(ending.Done) {
					t.Errorf("exit %d, the ignored file is there %v, the roster: %v\n%s\n%s", code, exists(ignored), err, after, out)
				}
				return
			}
			if !exists(ignored) {
				t.Errorf("the ignored file is gone")
			}
			if after, err := os.ReadFile(p.file); err != nil || string(after) != string(before) {
				t.Errorf("the roster changed: %v\n%s", err, after)
			}
			if code != ending.Code(ending.Refused) || strings.Contains(out, "stand-down") {
				t.Errorf("exit %d", code)
			}
			says(t, "remove", out, "refused", "builder stays in the roster", keptFor(cwd, "builder"))
		})
	}
}

// prune keeps an agent's old scratch, and the whole state folder of an agent
// no roster names, while a session works below the agent's folder, or in it in
// another letter case, the file system's word on which was read or not; the
// Engine's round, which deletes with no person there, keeps the same. Where
// the disk keeps the two cases apart it is another folder's, and they go.
//
// What it costs when this fails: a session that runs loses the files it keeps
// outside its worktree, by hand or in the night by the Engine.
func TestPruneKeepsTheFilesOfASessionInAnAgentsFolder(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for _, c := range []struct { //nolint:paralleltest // serial: newProject sets the environment
		name string
		at   func(*project, string) string
		same spec.Tri
		says bool // the session is not the agent's, and is named
		goes bool // the session is in another folder, and the file is deleted
	}{
		{"below it", (*project).below, spec.No, true, false},
		{"in another case, unread", (*project).inCapitals, spec.Unread, true, false},
		{"in another case, one folder", (*project).inCapitals, spec.Yes, false, false},
		{"in another case, two folders", (*project).inCapitals, spec.No, false, true},
		{"by its short name, unread", (*project).byShortName, spec.Unread, true, false},
	} {
		for _, agent := range []string{"builder", "gone"} { // one in the roster, one in none
			for _, by := range []string{"by hand", "the round"} {
				t.Run(c.name+", "+agent+", "+by, func(t *testing.T) {
					p := newProject(t, oneBuilder)
					sameFolder(t, c.same)
					cwd := p.byHand(t, c.at(p, agent))
					old := oldFile(t, filepath.Join(envDirs(t).State, "acme", "agents", agent, "scratch", "old.md"))
					dryRun(t, false)
					if by == "by hand" {
						out, code := capture(t, func() int { return Prune(PruneOptions{File: p.file}) })
						if code != 0 {
							t.Errorf("exit %d", code)
						}
						if c.says {
							says(t, "prune", out, "keep", keptFor(cwd, agent))
						}
					} else {
						fl, code := openFleet(envDirs(t), p.file)
						if code != 0 {
							t.Fatalf("the fleet did not open: exit %d", code)
						}
						bg := beside.New(t.Context(), fl.Dirs, "acme", func() time.Time { return time.Now().Add(-time.Hour) }, t.Logf) // a loop an hour old: a new one holds the day's prune back
						out, _ := capture(t, func() int { pruneRound(t.Context(), fl, nil, bg); bg.Wait(); return 0 })
						says(t, "the round", out, "the Engine's prune runs beside the round")
					}
					if exists(old) == c.goes {
						t.Errorf("the old file is there %v, want it gone %v", exists(old), c.goes)
					}
				})
			}
		}
	}
}

// A launcher that holds a workspace by skein's reading is told it could not
// be read, which holds it, for a session below the agent's folder, and that
// the agent runs, for one in the folder in another letter case.
//
// What it costs when this fails: a workspace is archived, and a session
// workspace's scratch deleted, under a session that runs.
func TestALaunchersHoldKeepsASessionInAnAgentsFolder(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, oneBuilder)
	sameFolder(t, spec.Yes)
	f, err := rostertree.LoadRoster(envDirs(t), p.file)
	if err != nil {
		t.Fatal(err)
	}
	ask := func() (bool, string) {
		return statusRead{dirs: envDirs(t)}.sessionAlive(f)(t.Context(), "builder", filepath.Join(p.home, "agents", "builder"))
	}
	cwd := p.byHand(t, p.below("builder"))
	if runs, why := ask(); runs || !strings.Contains(why, keptFor(cwd, "builder")) {
		t.Errorf("below it: runs %v, why %q", runs, why)
	}
	p.byHand(t, p.inCapitals("builder"))
	if runs, why := ask(); !runs || why != "" {
		t.Errorf("in another case: runs %v, why %q", runs, why)
	}
}

// A session in the agent's folder in another letter case is the agent's to
// status and start where the file system says it is one folder, so nothing
// starts beside it, and nobody's where it says they are two. One below the
// folder is nobody's: the start goes ahead, and its plan names the session.
//
// What it costs when this fails: two sessions work in one worktree, each
// writing over the other's changes, or a person is not told of the one there.
func TestStartAndStatusReadASessionInAnAgentsFolder(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for _, c := range []struct { //nolint:paralleltest // serial: newProject sets the environment
		name          string
		at            func(*project, string) string
		same          spec.Tri
		theirs, tells bool
	}{
		{"in another case, one folder", (*project).inCapitals, spec.Yes, true, false},
		{"in another case, two folders", (*project).inCapitals, spec.No, false, false},
		{"by its short name, one folder", (*project).byShortName, spec.Yes, true, false},
		{"by a short name of another", (*project).byShortName, spec.No, false, false},
		{"below it", (*project).below, spec.No, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, oneBuilder)
			p.worktree(t, "builder")
			sameFolder(t, c.same)
			cwd := p.byHand(t, c.at(p, "builder"))
			want, starts := contract.NotStarted, 1
			if c.theirs {
				want, starts = contract.Working, 0
			}
			r, code := ReadStatus(t.Context(), envDirs(t), p.file)
			if code != 0 || len(r.Agents) != 1 || r.Agents[0].State != string(want) {
				t.Errorf("status: exit %d, want %s: %+v", code, want, r.Agents)
			}
			dryRun(t, false)
			out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
			if s := p.starts(); code != 0 || len(s) != starts {
				t.Errorf("start: exit %d, started %v\n%s", code, s, out)
			}
			if n := strings.Count(out, "builder starts beside another session: "+keptFor(cwd, "builder")); (n == 1) != c.tells || n > 1 {
				t.Errorf("the plan names the session %d times:\n%s", n, out)
			}
		})
	}
}

// rename refuses while a session that is not the agent's works in its worktree
// or below it, in the dry run too, and names it: the folder and the roster are
// as they were. With none there, or one in a folder the disk keeps apart, it moves the worktree, and one in a folder the
// roster names, which rename leaves where it is, holds nothing.
//
// What it costs when this fails: a person's session is left in a folder that
// is gone, and what it writes next lands nowhere anyone looks.
func TestRenameLeavesAWorktreeInUse(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for _, c := range []struct { //nolint:paralleltest // serial: as above
		name    string
		at      func(*project, string) string // nil for no session
		same    spec.Tri
		named   bool // the roster names the folder
		refused bool
	}{
		{"below", (*project).below, spec.Unread, false, true},
		{"case", (*project).inCapitals, spec.Unread, false, true},
		{"apart", (*project).inCapitals, spec.No, false, false},
		{"none", nil, spec.Unread, false, false},
		{"named", (*project).below, spec.Unread, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, oneBuilder)
			sameFolder(t, c.same)
			dir := p.addedWorktree(t)
			if c.named {
				putFile(t, p.file, strings.Replace(oneBuilder, `repo = "me/acme"`, `repo = "me/acme", dir = `+js(dir), 1), 0o600)
			}
			cwd := ""
			if c.at != nil {
				cwd = p.byHand(t, c.at(p, "builder"))
			}
			before, err := os.ReadFile(p.file)
			if err != nil {
				t.Fatal(err)
			}
			for _, dry := range []bool{true, false} {
				dryRun(t, dry)
				out, code := capture(t, func() int { return Rename(RenameOptions{File: p.file, Old: "builder", New: "scout"}) })
				after, err := os.ReadFile(p.file)
				if err != nil {
					t.Fatal(err)
				}
				want := ending.Done
				if c.refused {
					want = ending.Refused
				} else if dry {
					want = ending.NeedsYou
				}
				if code != ending.Code(want) {
					t.Errorf("dry run %v: exit %d, want %s\n%s", dry, code, want, out)
				}
				if c.refused {
					says(t, "rename", out, "builder keeps its name", keptFor(cwd, "builder"))
				}
				moves := !dry && !c.refused
				if exists(dir) != (!moves || c.named) || (string(after) != string(before)) != moves {
					t.Errorf("dry run %v: the folder is there %v, the roster:\n%s", dry, exists(dir), after)
				}
			}
		})
	}
}

// A clean stop's prune deletes the agent's old scratch though the list still
// holds the session it closed, and keeps it while another works in the agent's
// folder or below it, in any spelling, or holds the closed conversation in
// another process. What can't be told keeps it too.
//
// What it costs when this fails: a stop deletes the files a person's session
// reads, or, where it takes the session it closed for a live one, never
// prunes.
func TestAStopsPruneKeepsTheFilesOfAnotherSession(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	const id = "11111111-1111-4111-8111-111111111111" // the session byHand lists
	folder := func(p *project, agent string) string { return filepath.Join(p.home, "agents", agent) }
	for _, c := range []struct { //nolint:paralleltest // serial: as above
		name   string
		at     func(*project, string) string // nil for no session
		same   spec.Tri
		closed loop.Stopping
		goes   bool
	}{
		{"none", nil, spec.No, loop.Stopping{Session: "s-closed"}, true},
		{"itself, still listed", folder, spec.No, loop.Stopping{Session: id, PID: os.Getpid()}, true},
		{"itself, its process unread", folder, spec.No, loop.Stopping{Session: id}, true},
		{"its conversation in another process", folder, spec.No, loop.Stopping{Session: id, PID: 1 << 30}, false},
		{"another in its very folder", folder, spec.No, loop.Stopping{Session: "s-closed"}, false},
		{"another below it", (*project).below, spec.No, loop.Stopping{Session: "s-closed"}, false},
		{"another case, one folder", (*project).inCapitals, spec.Yes, loop.Stopping{Session: "s-closed"}, false},
		{"another case, two folders", (*project).inCapitals, spec.No, loop.Stopping{Session: "s-closed"}, true},
		{"another case, unread", (*project).inCapitals, spec.Unread, loop.Stopping{Session: "s-closed"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, oneBuilder)
			sameFolder(t, c.same)
			if c.at != nil {
				p.byHand(t, c.at(p, "builder"))
			}
			old := oldFile(t, filepath.Join(envDirs(t).State, "acme", "agents", "builder", "scratch", "old.md"))
			dryRun(t, false)
			fl, code := openFleet(envDirs(t), p.file)
			if code != 0 {
				t.Fatalf("the fleet did not open: exit %d", code)
			}
			c.closed.Name, c.closed.Dir = "builder", folder(p, "builder")
			if out, _ := capture(t, func() int { pruneStopped(t.Context(), fl, c.closed, true); return 0 }); exists(old) == c.goes {
				t.Errorf("the old scratch is there %v, want it gone %v:\n%s", exists(old), c.goes, out)
			}
		})
	}
}
