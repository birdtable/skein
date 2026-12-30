package hooks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A held push is judged in the folder it runs in, which cd and git -C
// name, not the session's: the repo, what the push carries and its default
// branch are read there. A folder that can't be read refuses (R9). The
// session is in /work/shop, whose repo the paused phase holds; /work/hq is
// the one repo it lets through.
//
// What it costs when this fails: a push of a held repo lands from a session
// that sits in an allowed one, and a push the phase lets through is refused.
func TestAHeldPushIsJudgedInTheFolderItRunsIn(t *testing.T) {
	t.Parallel()
	repos := map[string]string{"/work/shop": "acme/shop", "/work/hq": "acme/hq", "/work/shop-wt": "acme/shop"}
	for _, c := range []struct {
		name, cwd, line string
		denied          bool
	}{
		{"git -C an allowed repo", "/work/shop", "git -C /work/hq push", false},
		{"git -C a held repo", "/work/hq", "git -C /work/shop push", true},
		{"git -C relative", "/work/shop", "git -C ../hq push", false},
		{"cd to an allowed repo", "/work/shop", "cd /work/hq && git push", false},
		{"cd to an allowed repo, piped", "/work/shop", "cd ../hq && git push 2>&1 | tail -3", false},
		{"cd to a held repo", "/work/hq", "cd /work/shop && git push", true},
		{"a push in a worktree", "/work/hq", "git -C /work/shop-wt push -u origin HEAD", true},
		{"a second push of the line", "/work/hq", "git push && git -C /work/shop push", true},
		{"a cd that may not have taken effect", "/work/shop", "cd /work/hq; git push", true},
		{"a cd in a subshell", "/work/shop", "(cd /work/hq) && git push", true},
		{"a cd in another shell", "/work/shop", `bash -c "cd /work/hq" && git push`, true},
		{"a push after a cd's chain failed", "/work/shop", "cd /work/hq && git push || git push", true},
		{"a folder the shell expands", "/work/hq", "cd $OTHER && git push", true},
		{"a folder that is no repo", "/work/hq", "git -C /work/gone push", true},
		{"a deploy after an allowed push", "/work/shop", "git -C /work/hq push && make deploy prod", true},
		{"a deploy in a held repo", "/work/hq", "cd /work/shop && make deploy prod", true},
		{"a deploy in an allowed repo", "/work/shop", "cd /work/hq && make deploy prod", false},
		{"a line no shell reads", "/work/hq", "cd /work/shop && git push 'unclosed", true},
		{"git by its path", "/work/hq", "/box/bin/git -C /work/shop push", true},
		{"git in capitals", "/work/hq", "GIT -C /work/shop push", true},
		{"git in capitals in an allowed repo", "/work/shop", "GIT -C /work/hq push", false},
		{"cd back to the session's folder", "/work/hq", "cd /work/hq && git push", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newGuardWorld(t, "builder-2", pausedFile)
			w.d.Remote = func(_ context.Context, dir string) (string, error) {
				if r, ok := repos[path.Clean(undriven(dir))]; ok {
					return r, nil
				}
				return "", errors.New("no such folder")
			}
			r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: driven(c.line), Cwd: whole(c.cwd)}, nil, w.d)
			if (r.Deny != "") != c.denied {
				t.Errorf("%q from %s: denied %q, want denied %v", c.line, c.cwd, r.Deny, c.denied)
			}
		})
	}
}

// A push whose repo is set apart from its folder can't be read, so it is
// held where the phase holds any repo, though the session's own folder is
// the one repo let through.
//
// What it costs when this fails: a push of a held repo lands from a session
// that sits in an allowed one.
func TestAPushWhoseRepoIsSetAsideIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, line string }{
		{"GIT_DIR=", "GIT_DIR=/work/shop/.git git push"},
		{"a value the shell expands", "GIT_DIR=$d git push"},
		{"--git-dir", "git --git-dir=/work/shop/.git push"},
		{"env -C", "env -C /work/shop git push"},
		{"in a skein job", "skein job push -- env -C /work/shop git push origin x"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newGuardWorld(t, "builder-2", pausedFile)
			w.d.Remote = func(context.Context, string) (string, error) { return "acme/hq", nil }
			r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: driven(c.line), Cwd: whole("/work/hq")}, nil, w.d)
			if !strings.Contains(r.Deny, "can't be read") {
				t.Errorf("%q: denied %q, want it held as unread", c.line, r.Deny)
			}
		})
	}
}

// skein job runs what follows its --, so a push there is held as one is:
// by the phase, by a deny rule of the roster's, and by the landing rule.
//
// What it costs when this fails: a push of a held repo, or of an unproven
// tree, lands because the line names a job first.
func TestAPushInASkeinJobIsHeld(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"skein job tests -- git push", "skein job anything -- git -C /work/shop push origin x"} {
		w := newGuardWorld(t, "builder-2", pausedFile)
		w.d.Remote = func(context.Context, string) (string, error) { return "acme/shop", nil }
		if r := Gate(bashEvent(driven(line)), nil, w.d); !strings.Contains(r.Deny, "the phase is paused") {
			t.Errorf("%q: denied %q, want the phase's refusal", line, r.Deny)
		}
	}

	// a deny rule of the builders' kind
	roster := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(roster, os.DirFS(filepath.Dir(fixtures.Roster("acme")))); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(roster, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kind, append([]byte("deny = [\"Bash(git push --force*)\"]\n"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(roster, "skein.toml"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	w := newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
	w.d.Load = func(string) (*Project, error) { return &Project{Tree: tr}, nil }
	if r := Gate(bashEvent("skein job tests -- git push --force"), nil, w.d); !strings.Contains(r.Deny, "the roster denies") {
		t.Errorf("a denied command in a job: denied %q, want the rule's refusal", r.Deny)
	}

	// the landing rule, on a tree nothing proves
	w = newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
	load := w.d.Load
	w.d.Load = func(name string) (*Project, error) {
		p, err := load(name)
		if err == nil {
			p.Tree.Formation.Gate = &domainroster.Gate{LandRequires: domainroster.LandVerdict}
		}
		return p, err
	}
	w.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	w.d.Runs = func(*domainroster.Formation, domainroster.Runs) (spec.RunSource, error) {
		return nil, errors.New("not read here")
	}
	w.d.Recent = func(context.Context, string, string, int) ([]spec.Commit, error) {
		return []spec.Commit{{SHA: "c3c3c3c3c3c3c3", Tree: "3333333333"}}, nil
	}
	w.d.Proofs = func(context.Context, *domainroster.Formation, time.Time, func(*domainroster.Formation, domainroster.Runs) (spec.RunSource, error)) (func(string) bool, []string) {
		return func(string) bool { return false }, nil
	}
	if r := Gate(bashEvent("skein job tests -- git push origin HEAD:main"), nil, w.d); r.Deny == "" {
		t.Error("an unproven tree was landed from a job")
	}
}

// A wrapper or a shell is read through however it is named, so a push behind
// one is judged in its own folder, and a line with no push goes through.
//
// What it costs when this fails: a push of a held repo lands behind env.exe,
// or every line with bash.exe in it is refused.
func TestALineBehindAWrapperByAnyNameIsRead(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"env.exe git status":                           "",
		"bash.exe -c 'git -C /work/hq push'":           "",
		"env.exe git -C /work/shop push":               "the phase is paused",
		`'C:\tools\Timeout' 60 git -C /work/shop push`: "the phase is paused",
		"BASH -c 'cd /work/shop && git push'":          "the phase is paused",
		"SKEIN job x -- git -C /work/shop push":        "the phase is paused",
		"env.exe -C /work/shop git push":               "can't be read: env runs the command in another folder",
		"$x/bash -c 'git push'":                        "can't be read: $x/bash, which reads a script, is named by a word the shell expands",
		"sudo -u $U git push":                          "can't be read: sudo is given words the shell expands",
		"git_dir=/work/shop/.git git push":             "can't be read: git_dir names a repo",
	} {
		w := newGuardWorld(t, "builder-2", pausedFile)
		w.d.Remote = func(_ context.Context, dir string) (string, error) {
			return "acme/" + path.Base(slashed(dir)), nil
		}
		r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: driven(line), Cwd: whole("/work/hq")}, nil, w.d)
		if (r.Deny == "") != (want == "") || !strings.Contains(r.Deny, want) {
			t.Errorf("%q: denied %q, want %q", line, r.Deny, want)
		}
	}
}

// onDisk is a disk that holds folders, each path with the folder it is, as
// Deps.SameFolder answers of it.
func onDisk(folders map[string]string) spec.SameFolder {
	return func(a, b string) spec.Tri {
		at, bt := folders[undriven(a)], folders[undriven(b)]
		switch {
		case at == "" || bt == "":
			return spec.Unread
		case at == bt:
			return spec.Yes
		}
		return spec.No
	}
}

// The session's own folder is known by the disk, not by its text: by a link's
// name or in another letter case it is the one whose unread repo the roster
// says, and a path that only reads the same once its .. is taken out is not.
//
// What it costs when this fails: a push from above a link's far end is judged
// as the session's own repo.
func TestTheSessionsFolderIsKnownByTheDisk(t *testing.T) {
	t.Parallel()
	disk := onDisk(map[string]string{
		"/work/shop": "shop", "/WORK/Shop": "shop", "/work/link": "shop", "/work/shop/far/..": "elsewhere", "/work/shop/sub/..": "shop",
	})
	for line, own := range map[string]bool{
		"git push":                         true,
		"git -C /WORK/Shop push":           true,
		"git -C /work/link push":           true,
		"git -C /work/shop/sub/.. push":    true,
		"git -C /work/shop/far/.. push":    false,
		"git -C /work/shop -C far/.. push": false,
	} {
		w := newGuardWorld(t, "builder-2", pausedFile) // Remote reads no repo
		w.d.SameFolder = disk
		line = strings.ReplaceAll(driven(line), "/WORK/", strings.TrimSuffix(driven("/work/"), "work/")+"WORK/")
		r := Gate(bashEvent(line), nil, w.d)
		if want := map[bool]string{true: "the phase is paused", false: "can't be read: no origin"}[own]; !strings.Contains(r.Deny, want) {
			t.Errorf("%q: denied %q, want %q", line, r.Deny, want)
		}
	}
}

// A push from a folder that is not there as the line is judged is refused,
// where the phase holds a repo, where a landing needs a verdict and where the
// roster is pushed: the line may make it before it pushes.
//
// What it costs when this fails: a line that clones the fleet's repo, breaks
// its roster and pushes it goes through unread.
func TestAPushFromAFolderNotThereYetIsHeld(t *testing.T) {
	t.Parallel()
	building := `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`
	for name, phase := range map[string]string{"a held phase": pausedFile, "land_requires": building, "the roster": building} {
		for line, held := range map[string]bool{
			"git clone acme/hq /work/new && cd /work/new && git push origin HEAD:main": true,
			"git -C /work/nul push origin HEAD:main":                                   true,
			"git -C /work/hq push origin HEAD:x":                                       false,
		} {
			w := newGuardWorld(t, "builder-2", phase)
			w.d.SameFolder = onDisk(map[string]string{"/work/shop": "shop", "/work/hq": "hq"})
			w.d.Remote = func(context.Context, string) (string, error) { return "acme/hq", nil }
			w.d.Default = func(context.Context, string) (string, error) { return "main", nil }
			switch name {
			case "land_requires":
				load := w.d.Load
				w.d.Load = func(project string) (*Project, error) {
					p, err := load(project)
					if err == nil {
						p.Tree.Formation.Gate = &domainroster.Gate{LandRequires: domainroster.LandVerdict}
					}
					return p, err
				}
			case "the roster":
				w.d.PushedRoster = func(context.Context, string, string, string, bool) (bool, error) { return false, nil }
			}
			r := Gate(bashEvent(driven(line)), nil, w.d)
			if (r.Deny != "") != held || held && !strings.Contains(r.Deny, "can't be read") {
				t.Errorf("%s: %q: denied %q, want held %v", name, line, r.Deny, held)
			}
		}
	}
}

// What a push carries is read where it runs: a docs-only push from another
// folder goes through, though the session's own folder carries code.
func TestADocsPushIsReadInItsOwnFolder(t *testing.T) {
	t.Parallel()
	w := newGuardWorld(t, "builder-2", pausedFile)
	w.d.Remote = func(context.Context, string) (string, error) { return "acme/shop", nil }
	w.d.Outgoing = func(_ context.Context, dir string) ([]string, error) {
		if strings.HasSuffix(slashed(dir), "/docs-wt") {
			return []string{"docs/a.md"}, nil
		}
		return []string{"main.go"}, nil
	}
	if r := Gate(bashEvent(driven("git -C /work/docs-wt push")), nil, w.d); r.Deny != "" {
		t.Errorf("a docs-only push of another folder was refused: %q", r.Deny)
	}
	if r := Gate(bashEvent("git push"), nil, w.d); r.Deny == "" {
		t.Error("the session's code push went through")
	}
}

// The landing rule reads the default branch and the commits where the push
// runs: a push of a proven tree from another folder lands, and one of an
// unproven tree is held, whatever the session's own folder has. A folder that
// can't be read is held where the roster asks for a verdict.
//
// What it costs when this fails: an unproven tree lands on a default branch
// because the session sits in a clone whose tip is proven.
func TestALandingIsReadInTheFolderThePushRunsIn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, line string
		denied     bool
	}{
		{"the session's proven tree", "git push origin HEAD:main", false},
		{"git -C an unproven tree", "git -C /work/unproven push origin HEAD:main", true},
		{"cd to an unproven tree", "cd /work/unproven && git push origin HEAD:main", true},
		{"git -C a proven tree", "cd /work/unproven && git -C /work/shop push origin HEAD:main", false},
		{"a folder the shell expands", `git -C "$OTHER" push origin HEAD:main`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
			load := w.d.Load
			w.d.Load = func(name string) (*Project, error) {
				p, err := load(name)
				if err == nil {
					p.Tree.Formation.Gate = &domainroster.Gate{LandRequires: domainroster.LandVerdict}
				}
				return p, err
			}
			w.d.Default = func(context.Context, string) (string, error) { return "main", nil }
			w.d.Runs = func(*domainroster.Formation, domainroster.Runs) (spec.RunSource, error) {
				return nil, errors.New("not read here")
			}
			w.d.Recent = func(_ context.Context, dir, _ string, _ int) ([]spec.Commit, error) {
				if strings.HasSuffix(slashed(dir), "/unproven") {
					return []spec.Commit{{SHA: "c3c3c3c3c3c3c3", Tree: "3333333333"}}, nil
				}
				return []spec.Commit{{SHA: "c2c2c2c2c2c2c2", Tree: "2222222222"}}, nil
			}
			w.d.Proofs = func(context.Context, *domainroster.Formation, time.Time, func(*domainroster.Formation, domainroster.Runs) (spec.RunSource, error)) (func(string) bool, []string) {
				return func(tree string) bool { return tree == "2222222222" }, nil
			}
			if r := Gate(bashEvent(driven(c.line)), nil, w.d); (r.Deny != "") != c.denied {
				t.Errorf("%q: denied %q, want denied %v", c.line, r.Deny, c.denied)
			}
		})
	}
}

// Where the separator is \, a cd to Git Bash's /c/other is a push judged in
// C:/other, the folder the system knows. Elsewhere /c/other is a folder as
// any, and judged as written.
//
// What it costs when this fails: a push the phase lets through is refused,
// its folder read under a name the system does not know.
func TestAPushAfterAGitBashCdIsJudgedOnItsDrive(t *testing.T) {
	t.Parallel()
	want := whole("/other")
	if !drives() {
		want = gitBashC + "/other"
	}
	var asked []string
	w := newGuardWorld(t, "builder-2", pausedFile)
	w.d.Remote = func(_ context.Context, dir string) (string, error) {
		asked = append(asked, slashed(dir))
		if slashed(dir) == want {
			return "acme/hq", nil
		}
		return "", errors.New("no such folder")
	}
	r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: "cd " + gitBashC + "/other && git push", Cwd: whole("/work/shop")}, nil, w.d)
	if r.Deny != "" {
		t.Errorf("a push of an allowed repo was refused, its repo asked in %q: %q", asked, r.Deny)
	}
}

// A cd to a folder with no drive, Git Bash's /box/other, is one the system
// would read as another folder on its own drive, so a push from it is refused
// where the phase holds a repo, whatever that other folder's repo is. A
// system with no drives reads it as written, and the push goes through.
//
// What it costs when this fails: a held repo's push goes through, judged by
// the repo of a folder that only has the same name.
func TestAPushFromAFolderOnlyGitBashKnowsIsHeld(t *testing.T) {
	t.Parallel()
	const other = "/box/other"
	for _, line := range []string{"cd " + other + " && git push", "git -C " + other + " push", "cd " + other + "; cd " + whole("/other") + "; git push", "cd ../../.." + other + " && git push"} {
		w := newGuardWorld(t, "builder-2", pausedFile)
		w.d.Remote = func(context.Context, string) (string, error) { return "acme/hq", nil } // the repo the phase lets through
		r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: line, Cwd: whole("/work/me")}, nil, w.d)
		if held := strings.Contains(r.Deny, other+", a folder only Git Bash knows"); held != drives() || (r.Deny != "") != drives() {
			t.Errorf("%q: %q, want it held, naming the folder: %v", line, r.Deny, drives())
		}
	}
}

// A push from a folder that is no repo is refused, where the phase holds a
// repo and where a landing needs a verdict: which repo it is of was not read.
//
// What it costs when this fails: a folder the gate read wrongly, and found no
// repo in, lets a held push through.
func TestAPushFromAFolderThatIsNoRepoIsHeld(t *testing.T) {
	t.Parallel()
	for name, phase := range map[string]string{
		"a held phase": pausedFile, "land_requires": `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`} {
		for _, line := range []string{"cd ../nowhere && git push origin HEAD:main", "git -C " + whole("/nowhere") + " push origin HEAD:main"} {
			w := newGuardWorld(t, "builder-2", phase)
			load, none := w.d.Load, errors.New("not a git repository")
			w.d.Load = func(project string) (*Project, error) {
				p, err := load(project)
				if err == nil && name == "land_requires" {
					p.Tree.Formation.Gate = &domainroster.Gate{LandRequires: domainroster.LandVerdict}
				}
				return p, err
			}
			w.d.Remote = func(context.Context, string) (string, error) { return "", none }
			w.d.Default = func(context.Context, string) (string, error) { return "", none }
			w.d.Recent = func(context.Context, string, string, int) ([]spec.Commit, error) { return nil, none }
			w.d.Runs = func(*domainroster.Formation, domainroster.Runs) (spec.RunSource, error) { return nil, none }
			if r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: line, Cwd: whole("/work/me")}, nil, w.d); !strings.Contains(r.Deny, none.Error()) {
				t.Errorf("%s: %q: %q, want it refused for %v", name, line, r.Deny, none)
			}
		}
	}
}

// gitBashC is drive C: as Git Bash writes it.
const gitBashC = "/c"

// drives is whether a whole path of this system names a drive.
func drives() bool { return filepath.IsAbs("C:/") }

// driven is line with its /work folders on a drive where the system has
// drives: with none they are Git Bash's own there. undriven takes it off.
func driven(line string) string {
	if !drives() {
		return line
	}
	return strings.ReplaceAll(line, "/work/", gitBashC+"/work/")
}

// whole is dir as a whole path of this system: on C: where it has drives, and
// as written where it has none, since C:/work is a relative path there.
func whole(dir string) string {
	if !drives() {
		return dir
	}
	return "C:" + dir
}

func undriven(dir string) string { return strings.TrimPrefix(slashed(dir), "C:") }

func slashed(dir string) string { return strings.ReplaceAll(dir, `\`, "/") }

// guardedRuns counts the runs of the counting test in this process, so each
// run's rules are ones nothing has worked out before (go test -count).
var guardedRuns atomic.Int64 //nolint:gochecknoglobals // a run of the test in one process is told from the last

// A guarded call reads the deny rules under their 0.6 names once: the next
// one, of the same agent or of another with the same list, works out none.
//
// What it costs when this fails: an Engine spends whole cores on the same
// rules, and every tool call of every agent waits for it.
func TestASecondGuardedCallWorksOutNoRuleAgain(t *testing.T) { //nolint:paralleltest // serial: it reads the process's own count
	w := newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
	roster := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(roster, os.DirFS(filepath.Dir(fixtures.Roster("acme")))); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(roster, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	agent := fmt.Sprintf("second-call-%d", guardedRuns.Add(1))
	deny := fmt.Sprintf("deny = [\"Bash(skein park %s*)\", \"Bash(*; prune %s *)\"]\n", agent, agent)
	if err := os.WriteFile(kind, append([]byte(deny), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	w.d.Load = func(string) (*Project, error) { // read anew at each call, as the Engine does once a file moved
		tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(roster, "skein.toml"), Machine: fixtures.Machine()})
		return &Project{Tree: tr}, err
	}
	call := func() int64 {
		before := retired.Worked()
		if r := Gate(bashEvent("skein agent pause "+agent), nil, w.d); !strings.Contains(r.Deny, "the roster denies") {
			t.Fatalf("denied %q, want the rule's refusal under its 0.6 name", r.Deny)
		}
		Gate(bashEvent("ls"), nil, w.d)
		return retired.Worked() - before
	}
	if n := call(); n == 0 {
		t.Fatal("the first call worked out no rule, so the count says nothing")
	}
	if n := call(); n != 0 {
		t.Errorf("the second call worked out %d answers again, want none", n)
	}
}
