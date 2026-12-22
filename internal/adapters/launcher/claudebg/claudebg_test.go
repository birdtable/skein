package claudebg

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.Launcher   = (*Launcher)(nil)
	_ spec.AllLister  = (*Launcher)(nil)
	_ spec.OneAsker   = (*Launcher)(nil)
	_ spec.DeadCloser = (*Launcher)(nil)
)

const sid = "0f1e2d3c-4b5a-4968-8776-655443322110"

// T-66, the launcher's argv: a start built by the runtime becomes claude
// --bg with the name, the plugin and the settings, and no --session-id or
// --autocompact, which --bg does not take (C-35); the prompt stays last
// after --; and the start's folder and environment lead it as env words,
// sorted, so the line reads the same every time.
//
// What it costs when this fails: a background session started in the
// wrong folder or without its binding, or with a flag --bg drops with a
// warning nobody reads.
func TestABackgroundStartIsOneLineAPersonCouldRead(t *testing.T) {
	t.Parallel()
	c, err := (&claude.Claude{}).Start(spec.StartSpec{Project: "acme", Agent: "builder-2", SessionID: sid, Name: "builder-2",
		Model: "opus", Context: 200_000, PluginDir: "/s/plugin", Settings: "/s/settings.json", Prompt: "--help me", ConfigDir: "/h/work"})
	if err != nil {
		t.Fatal(err)
	}
	c.Dir, c.Env = "/w/builder 2", map[string]string{"SKEIN_PROJECT": "acme", "CLAUDE_CONFIG_DIR": "/h/work"}
	argv, err := Argv(c)
	if err != nil {
		t.Fatal(err)
	}
	want := "env -C '/w/builder 2' CLAUDE_CONFIG_DIR=/h/work SKEIN_PROJECT=acme claude --bg --name=builder-2 --model opus --plugin-dir /s/plugin --settings /s/settings.json -- '--help me'"
	if got := argvLine(argv); got != want {
		t.Errorf("\n%s\nwant\n%s", got, want)
	}
	bare, err := Argv(spec.Command{Argv: []string{Name, "--resume", sid}})
	if got := argvLine(bare); err != nil || got != "claude --bg --resume "+sid {
		t.Errorf("a command with no folder and no environment: %s, %v; want no env word", got, err)
	}
	if _, err := Argv(spec.Command{Argv: []string{"codex"}}); !errors.Is(err, ErrNotClaude) {
		t.Errorf("another runtime's command line: %v", err)
	}
	if _, err := Argv(spec.Command{Argv: []string{Name}, Env: map[string]string{"-C": "/elsewhere"}}); err == nil {
		t.Error("a variable named as an option of env was built into the line")
	}
}

// The launcher registers once under its name, with the state folder its
// records need, and says what it can do: it owns its resume and lists by
// its records, and it neither hosts another program nor types.
//
// What it costs when this fails: the planner promises a send or a command
// line this launcher cannot keep, or a wired launcher starts nothing for
// want of a state folder.
func TestTheLauncherIsRegisteredOnceAndSaysWhatItCanDo(t *testing.T) {
	t.Parallel()
	reg := new(seam.Registry[spec.LauncherFactory])
	if err := Register(reg); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg); err == nil {
		t.Error("a second claude launcher was registered")
	}
	f, ok := reg.Get(Name)
	if !ok {
		t.Fatal("the claude launcher was not registered")
	}
	l, ok := f(spec.LauncherOptions{Records: "/state"}).(*Launcher)
	if !ok || l.Records != "/state" || l.Run == nil {
		t.Fatalf("the factory made %+v, want a launcher with the state folder and a Runner", l)
	}
	if caps := l.Capabilities(); caps.Argv || caps.Send || !caps.NativeResume || !caps.Labels || !caps.NoAccount {
		t.Errorf("caps: %+v", caps)
	}
	if _, err := l.Start(t.Context(), "acme", "builder-2", builder("/w/builder-2")); !isRefusal(err) {
		t.Errorf("a launcher given no Runner started something: %v", err)
	}
}

// isRefusal is whether err is spec.Refuse's, of a line of the launcher's own: a
// command that did not run.
func isRefusal(err error) bool {
	r, ok := errors.AsType[*spec.Refusal](err)
	return ok && errors.Is(err, spec.ErrNotRun) && len(r.Argv) > 0 && slices.Contains(r.Argv, Name)
}

// owns is which file may spell each word of claude's that ends or opens a
// session: stop in the launcher's close, attach in the line a person runs,
// which the runtime's open.go builds too.
func owns() map[string]string { return map[string]string{"stop": "close.go", "attach": "open.go"} }

// No code path in the claude launcher or the runtime spells rm as a word it
// would run, and stop and attach are spelled only in the launcher file that
// owns each, by a scan of the string literals with the comments left out:
// rm deletes a worktree and judges R3 itself.
//
// What it costs when this fails: a second place ends a session, outside the
// close that checks the handle and marks the record, or something runs
// claude rm and an agent's unpushed work goes with its worktree.
func TestNoCodePathSpellsRm(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("*.go")
	// the runtime it hosts, internal/adapters/runtime/claude (#791), which was
	// this folder's parent before the launcher moved to the launchers (#786)
	parent, _ := filepath.Glob(filepath.Join("..", "..", "runtime", "claude", "*.go"))
	if len(parent) == 0 {
		t.Fatal("found no file of the runtime it hosts, so this scanned only the launcher")
	}
	spelled := map[string]int{}
	for _, name := range append(files, parent...) {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			v, _ := strconv.Unquote(lit.Value)
			owner, owned := owns()[v]
			if filepath.Dir(name) == "." {
				spelled[v]++
			}
			if v == "rm" || (owned && filepath.Base(name) != owner) {
				t.Errorf("%s spells %q", fset.Position(lit.Pos()), v)
			}
			return true
		})
	}
	if len(files) == 0 || len(parent) < 5 {
		t.Fatalf("scanned %d and %d files, so this checked nothing", len(files), len(parent))
	}
	for word, owner := range owns() {
		if spelled[word] != 1 {
			t.Errorf("the launcher spells %q %d times, want once, in %s: the scan no longer sees the word it runs", word, spelled[word], owner)
		}
	}
}
