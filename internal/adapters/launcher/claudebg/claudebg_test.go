package claudebg

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/seam"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Launcher = (*Launcher)(nil)

const sid = "0f1e2d3c-4b5a-4968-8776-655443322110"

// T-66, the launcher's argv: a start built by the runtime becomes claude
// --bg with the name, the plugin and the settings, and no --session-id or
// --autocompact, which --bg does not document (C-35); the prompt stays last
// after --; the agent's config home rides as env CLAUDE_CONFIG_DIR, since a
// background session is its home's supervisor's. The Runner of this build
// refuses it, and says what would have run.
//
// What it costs when this fails: a background session started in the
// wrong account's home, or with a flag --bg drops without a word.
func TestABackgroundStartIsArgvAndIsRefused(t *testing.T) {
	c, err := (&claude.Claude{}).Start(spec.StartSpec{Project: "acme", Agent: "builder-2", SessionID: sid, Name: "builder-2",
		Model: "opus", Context: 200_000, PluginDir: "/s/plugin", Settings: "/s/settings.json", Prompt: "--help me", ConfigDir: "/h/work"})
	if err != nil {
		t.Fatal(err)
	}
	argv, err := Argv(c)
	if err != nil {
		t.Fatal(err)
	}
	want := "env CLAUDE_CONFIG_DIR=/h/work claude --bg --name=builder-2 --model opus --plugin-dir /s/plugin --settings /s/settings.json -- '--help me'"
	if got := argvLine(argv); got != want {
		t.Errorf("\n%s\nwant\n%s", got, want)
	}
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
	l := f(spec.LauncherOptions{})
	var refused *spec.Refusal
	if _, err := l.Start(context.Background(), "acme", "builder-2", c); !errors.As(err, &refused) || argvLine(refused.Argv) != want {
		t.Errorf("the start was not refused with its argv: %v", err)
	}
	if _, err := Argv(spec.Command{Argv: []string{"codex"}}); !errors.Is(err, ErrNotClaude) {
		t.Errorf("another runtime's command line: %v", err)
	}
	if l.Capabilities().Argv || l.Capabilities().Send || !l.Capabilities().NativeResume {
		t.Errorf("caps: %+v", l.Capabilities())
	}
}

// A resume is claude --resume <id> --bg; a resume without --resume is
// refused; close, list and state wait for the launcher to run; send is
// never this launcher's.
func TestTheRestWaitsForTheLauncherToRun(t *testing.T) {
	var ran [][]string
	l := &Launcher{Run: func(_ context.Context, argv []string) ([]byte, error) { ran = append(ran, argv); return nil, nil }}
	c, _ := (&claude.Claude{}).Resume(spec.SessionRef{ID: sid}, spec.StartSpec{Agent: "hub"})
	if _, err := l.Resume(context.Background(), spec.Handle{}, c); !errors.Is(err, spec.ErrNotBuilt) || len(ran) != 1 || argvLine(ran[0]) != "claude --bg --resume "+sid {
		t.Errorf("%v %v", ran, err)
	}
	if _, err := l.Resume(context.Background(), spec.Handle{}, spec.Command{Argv: []string{"claude"}}); err == nil {
		t.Error("a resume with no --resume ran")
	}
	if err := l.Close(context.Background(), spec.Handle{}, 0); !errors.Is(err, spec.ErrNotBuilt) {
		t.Error(err)
	}
	if err := l.Send(context.Background(), spec.Handle{}, "x"); !errors.Is(err, spec.ErrNotSupported) {
		t.Error(err)
	}
	if _, err := l.List(context.Background(), "acme"); !errors.Is(err, spec.ErrNotBuilt) {
		t.Error(err)
	}
	if h, _, err := l.State(context.Background(), spec.Handle{}); !errors.Is(err, spec.ErrNotBuilt) || h.Is != spec.HoldUnread {
		t.Error(h, err)
	}
}

// No code path in the claude launcher or the runtime spells rm, stop or
// attach as a word it would run, by a scan of the string literals with the
// comments left out: rm judges R3 itself, and stop and attach are built
// only where a test holds them (open.go's attach, which is printed).
func TestNoCodePathSpellsRm(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	// the runtime it hosts, internal/adapters/runtime/claude (#791), which was
	// this folder's parent before the launcher moved to the launchers (#786)
	parent, _ := filepath.Glob(filepath.Join("..", "..", "runtime", "claude", "*.go"))
	if len(parent) == 0 {
		t.Fatal("found no file of the runtime it hosts, so this scanned only the launcher")
	}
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
			if v == "rm" || v == "stop" || (v == "attach" && filepath.Base(name) != "open.go") {
				t.Errorf("%s spells %q", fset.Position(lit.Pos()), v)
			}
			return true
		})
	}
	if len(files) == 0 || len(parent) < 5 {
		t.Fatalf("scanned %d and %d files, so this checked nothing", len(files), len(parent))
	}
}
