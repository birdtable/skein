package wire

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// adapters is the import path every adapter package is under.
const adapters = "github.com/birdtable/skein/internal/adapters/"

// edgesPkg is app/edges', where every wrapper's type is.
const edgesPkg = "github.com/birdtable/skein/internal/app/edges"

// registered are the adapter names the wiring reaches outside an
// edges.Wrap call because it registers the adapter into a registry of its
// own first, which a wrapper then copies into the build's: what this test
// reads of spec.Wired and spec.Channel below holds that each one comes out
// wrapped. Each is "<file>: <package>.<name>".
var registered = map[string]string{ //nolint:gochecknoglobals // the test's data, read only
	"wire_tmux.go: tmux.Register":         "into its own spec.Launchers; wireLaunchers wraps the factory",
	"wire_superset.go: superset.Register": "into its own spec.Launchers; wireLaunchers wraps the factory",
	"wire_orca.go: orca.Register":         "into its own spec.Launchers; wireLaunchers wraps the factory",
	"wire_claudebg.go: claudebg.Register": "into its own registry; wireLaunchers wraps the factory",
	"wire_claudebg.go: claudebg.Name":     "the launcher's name, a constant",
	"wire_claude.go: claude.Register":     "into its own spec.Launchers; wrapCaps wraps the session list",
	"wire_notify.go: notify.Register":     "into spec.Channel, whose For is then wrapped",
}

// unwrapped are the adapter values the wiring builds raw, each with why:
// a port app/edges has no Wrap for, or a value that calls nothing
// outside skein. Each is a row of its own.
var unwrapped = map[string]string{ //nolint:gochecknoglobals // the test's data, read only
	"wire_engineclient.go: engineclient.HookAt":       "the hook's question to the engine: an edge event is a file the hook would write for a question whose answer the engine records",
	"wire_engineclient.go: engineclient.TracesAt":     "reads the files the engine left in skein's state folder; it calls nothing outside skein",
	"wire_engineclient.go: engineclient.MarkRestart":  "writes the mark of a planned restart, a file of skein's state; it calls nothing outside skein",
	"wire_engineclient.go: engineclient.EndRestart":   "writes in that mark that the restart brought no Engine up; it calls nothing outside skein",
	"wire_engineclient.go: engineclient.ClearRestart": "takes that mark out; it calls nothing outside skein",
	"wire_database.go: databaseclient.OnDisk":         "names the databases' files in skein's state folder; it calls nothing outside skein",
	"wire_database.go: databaseclient.Held":           "reads skein-database's lock and its note, files of skein's state; it calls nothing outside skein",
	"wire_database.go: databaseclient.At":             "doctor's one question of skein's own skein-database, its health over the local socket, a reading and not an action, whose failure doctor words as unread",
	"wire_proc.go: proc.StartDetached":                "starts skein itself again as skein job --detach's run, which the job history and the run's own folder record; app/edges has no Wrap for it",
	"wire_shim.go: shim.Started":                      "whether a program's name is the shim's link's, which calls nothing",
	"wire_shim.go: shim.CLI":                          "the forge program's shim: it runs the agent's own call of gh as the agent asked, and app/edges has no Wrap for a spec.ForgeCLI",
	"wire_gitread.go: gitread.RefuseCheckoutConfig":   "git.Writer's check of the main clone before a worktree add, inside the write edges.WrapGitWrite records",
	"wire_account.go: account.Wire":                   "registers the view's switcher reader, cswap's files read raw as the view always has: an edge event per read would follow every page's poll",
	"wire_machine.go: machine.UserLookup":             "the host probe's user lookup; app/edges has no Wrap for it",
	"wire_ssh.go: ssh.Needs":                          "the programs doctor asks the ssh launcher's host for, a constant list that calls nothing",
	"wire_ssh.go: ssh.Probe":                          "doctor's read-only questions of the ssh launcher's host, each a `true` or `command -v` in batch mode that never accepts a key; app/edges has no Wrap for it",
	"wire_machine.go: service.Running":                "doctor's one question of the login service under WSL, whether it runs, whose failure doctor words as unread; app/edges has no Wrap for it",
	"wire_machine.go: machine.Volume":                 "what kind of volume holds a folder doctor names, an unread one worded by doctor; it calls nothing outside skein",
	"wire_machine.go: machine.Screen":                 "the GUI guard's screen read, inside the PreToolUse entry that records the step and what it could not read; app/edges has no Wrap for it",
	"wire_superset.go: superset.Titles":               "the titles' cache: its one outside call is the Runner edges.WrapTitles records",
	"wire_superset.go: superset.TitlesTTL":            "the titles' cache time, a constant",
	"wire_claude.go: claude.ReadEvent":                "parses a hook event skein was handed; it calls nothing outside skein",
	"wire_claude.go: claude.Encode":                   "encodes a hook's answer for Claude; it calls nothing outside skein",
	"wire_claude.go: claude.EncodeDeny":               "encodes a hook's denial for Claude; it calls nothing outside skein",
	"wire_claude.go: claude.SessionFiles":             "the view's session reads; app/edges has no Wrap for them, and the view built its Lister raw before #841",
	"wire_gitread.go: gitread.ArmReads":               "lifecycle's HookReads, git's reads deciding a clone's hooks; app/edges has no Wrap for them",
	"wire_transcript.go: transcript.Reader":           "reads the transcripts' files on this machine; it calls nothing outside skein",
	"wire_disk.go: disk.Disk":                         "doctor's walk of the worktrees on this machine, a folder's entries and a link's text; it calls nothing outside skein",
	"wire_dirs.go: dirs.ReadHere":                     "names skein's folders from the environment it is handed; it calls nothing outside skein",
	"wire_dirs.go: dirs.SameFolder":                   "whether two spellings are one folder on this machine, two stats; it calls nothing outside skein",
	"wire_receipts.go: receipts.Folder":               "keeps an anchor's receipt as a file of skein's state; it calls nothing outside skein",
	"wire_proc.go: proc.Elevated":                     "R6's read of this process's own rights, root or an elevated token, through go-proc; it calls nothing outside skein",
	"wire_machine.go: machine.Read":                   "the view's figures of this machine, memory, cores, boot and the disk, read raw as the view always has; app/edges has no Wrap for them",
	"wire_proc.go: proc.ReadTable":                    "the view's process table, one sample every request shares, read raw as the view always has: spec.Processes's wrap would write an edge event per sample",
	"wire_proc.go: proc.Alive":                        "the view's liveness reads, one per session it lists, read raw as the view always has: spec.Processes's wrap would write an edge event for each",
	"wire_proc.go: proc.Footprint":                    "the view's memory figure of one process, read raw as the view always has; app/edges has no Wrap for it",
	"wire_proc.go: proc.OwnCPU":                       "a worker's reading of its own CPU time at a round's start and end, a reading and not an action: an edge event a round would fill the record with them",
	"wire_proc.go: proc.WatchExits":                   "a worker's notice that a process it holds has ended, a reading and not an action, which wakes the round that records what it does; app/edges has no Wrap for it",
	"wire_proc.go: proc.When":                         "parses a process's start text from the table; it calls nothing outside skein",
	"wire_gitread.go: gitread.Read":                   "the view's worktree status, kept per worktree behind its own time, read raw as the view always has: an edge event per read would follow every page's poll",
	"wire_gitread.go: gitread.KeepIn":                 "names the folder a clone's kept facts are written to, a setting: it calls nothing outside skein",
	"wire_gitread.go: gitread.DefaultBranch":          "the view's trust check of a worktree's repository, read raw as the view always has: an edge event per read would follow every page's poll",
}

// every adapter value cmd/skein builds is built through
// app/edges' Wrap for its port, so its calls are recorded (7.7 rule 10).
// Every file in cmd/skein is read, not only the wire files, so an adapter
// a later file wires raw (wire_query.go) fails here, by its name. An
// adapter reached outside an edges.Wrap call is either registered into a
// registry of its own that a wrapper copies (registered, which the values
// read from spec.Wired, spec.Channel, git's reads and the forge's
// tickets hold), or a
// named gap with its reason (unwrapped). A name in either list that the
// files no longer reach fails too, so neither list outlives its use.
//
// What it costs when this fails: an adapter's calls reach the outside with
// no edge event, so the record says nothing of the call that broke.
func TestEveryAdapterIsWrapped(t *testing.T) {
	t.Parallel()
	reached := map[string]bool{}
	for _, use := range adapterUses(t) {
		reached[use.key] = true
		_, reg := registered[use.key]
		_, gap := unwrapped[use.key]
		if !use.wrapped && !reg && !gap {
			t.Errorf("%s: the adapter %s is built raw: build it through its edges.Wrap", use.pos, use.name)
		}
	}
	for _, list := range []map[string]string{registered, unwrapped} {
		for key := range list {
			if !reached[key] {
				t.Errorf("%s is listed, but the wiring no longer reaches it outside an edges.Wrap call: take it out", key)
			}
		}
	}
	t.Run("the launchers", func(t *testing.T) {
		t.Parallel()
		for _, name := range spec.Wired.Names() {
			f, err := spec.Wired.Factory(name)
			if err != nil {
				t.Fatal(err)
			}
			wantWrapped(t, "the launcher "+name, f(spec.LauncherOptions{}))
		}
		if _, err := spec.Wired.Job(); err != nil {
			t.Errorf("the heavy-job host: %v", err)
		}
	})
	t.Run("claude's session list", func(t *testing.T) {
		t.Parallel()
		l, err := spec.Wired.RuntimeSessions(claudeName)
		if err != nil {
			t.Fatal(err)
		}
		wantWrapped(t, "claude's session list", l)
	})
	t.Run("the operator channel", func(t *testing.T) {
		t.Parallel()
		wantWrapped(t, "the operator channel", spec.Channel.For("https://box.example.com/skein"))
	})
	t.Run("git's reads", func(t *testing.T) {
		t.Parallel()
		wantWrapped(t, "git's reads", cmd.GitRead)
	})
	t.Run("git's write", func(t *testing.T) {
		t.Parallel()
		wantWrapped(t, "git's write", cmd.GitWrite)
	})
	t.Run("the Engine's host", func(t *testing.T) {
		t.Parallel()
		wantWrapped(t, "the Engine's host", cmd.Service)
	})
	t.Run("superset's terminal titles", func(t *testing.T) {
		t.Parallel()
		// read.Terminals is a method value whose Runner cannot be read back,
		// and a test never runs superset: its link in the table is the check
		if !slices.Contains(edges.Linked(), titlesLink()) {
			t.Errorf("superset's terminal titles are not linked: %+v", edges.Linked())
		}
	})
	t.Run("claude's login", func(t *testing.T) {
		t.Parallel()
		// cmd.ReadLogin is a func, which carries no package of its own, and
		// a reading here would read this machine's home: its link in the
		// table is the check
		if !slices.Contains(edges.Linked(), loginLink()) {
			t.Errorf("claude's login is not linked: %+v", edges.Linked())
		}
	})
	t.Run("the forge's tickets", func(t *testing.T) {
		t.Parallel()
		wantWrapped(t, "the forge's tickets", tickets.Reader())
	})
}

// the binary wires the two ports the view and the report read through,
// so neither is left to read as unread for want of a line here.
//
// What it costs when this fails: skein agent reads every agent's transcript
// as unread, and skein fleet report counts each verdict in a message as lost.
func TestTheBinaryWiresTheTranscriptPorts(t *testing.T) {
	t.Parallel()
	if _, err := spec.WiredTranscripts(); err != nil {
		t.Error(err)
	}
	if _, err := spec.WiredSessionFiles(); err != nil {
		t.Error(err)
	}
}

// the binary asks the file system whether two spellings of a folder are one,
// so a session is not left unmatched for want of a line here.
//
// What it costs when this fails: a session whose folder is written c: for C:
// is no agent's, and a start puts a second one beside it.
func TestTheBinaryWiresTheSameFolderAnswer(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	if ask := spec.WiredSameFolder(); ask == nil || ask(dir, dir) != spec.Yes {
		t.Error("the same-folder answer is not wired, or a folder is not itself")
	}
}

// wantWrapped fails unless v is one of app/edges' wrappers.
func wantWrapped(t *testing.T, what string, v any) {
	t.Helper()
	ty := reflect.TypeOf(v)
	if ty == nil {
		t.Errorf("%s is not wired", what)
		return
	}
	for ty.Kind() == reflect.Pointer {
		ty = ty.Elem()
	}
	if ty.PkgPath() != edgesPkg {
		t.Errorf("%s is a %s.%s, built raw: build it through its edges.Wrap", what, ty.PkgPath(), ty.Name())
	}
}

// adapterUse is one name of an adapter package a file of the wiring uses.
type adapterUse struct {
	key, name, pos string
	// wrapped is whether the name sits inside an edges.Wrap call.
	wrapped bool
}

// adapterUses are the uses of an adapter package's names in every Go file
// of cmd/skein but its tests.
func adapterUses(t *testing.T) []adapterUse {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var uses []adapterUse
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		pkgs := adapterImports(t, f)
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && pkgs[id.Name] {
				name := id.Name + "." + sel.Sel.Name
				uses = append(uses, adapterUse{key: filepath.Base(path) + ": " + name, name: name,
					pos: fset.Position(sel.Pos()).String(), wrapped: insideWrap(stack)})
			}
			return true
		})
	}
	return uses
}

// adapterImports are the names f gives the adapter packages it imports.
func adapterImports(t *testing.T, f *ast.File) map[string]bool {
	t.Helper()
	pkgs := map[string]bool{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(p, adapters) {
			continue
		}
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		pkgs[name] = true
	}
	return pkgs
}

// insideWrap is whether one of the nodes above the last in stack is a
// call of edges.Wrap<port>.
func insideWrap(stack []ast.Node) bool {
	return slices.ContainsFunc(stack[:len(stack)-1], func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		fn, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := fn.X.(*ast.Ident)
		return ok && id.Name == "edges" && strings.HasPrefix(fn.Sel.Name, "Wrap")
	})
}

// R1: the recorder writes an edge event only on a run given, or on
// the hook a runtime runs, which has no dry run. A dry run's reads, and a
// command's that changes nothing, write nothing.
//
// What it costs when this fails: every dry run writes the machine's spool,
// so "a dry run writes nothing" is false for every command (R1), or the
// hook's reads of the forge are in no record.
func TestOnlyAnAppliedRunOrTheHookRecords(t *testing.T) { //nolint:paralleltest // serial: it sets the process's arguments and the console's dry run
	keepArgs, keepDry := os.Args, cmd.Console().DryRun()
	t.Cleanup(func() { os.Args = keepArgs; cmd.Console().SetDryRun(keepDry) })
	for _, row := range []struct {
		args   []string
		dry    bool
		writes bool
	}{
		{[]string{"fleet", "start", "-n"}, true, false},
		{[]string{"agent", "stop", "builder-2"}, true, false},
		{[]string{"fleet", "show", "--json"}, true, false},
		{nil, true, false},
		{[]string{"fleet", "start"}, false, true},
		{[]string{"hook", "claude", "PreToolUse"}, true, true},
		{[]string{"--json", "hook", "claude", "Stop"}, true, true},
	} {
		os.Args = append([]string{"skein"}, row.args...)
		cmd.Console().SetDryRun(row.dry)
		wrote := 0
		if err := onApply(func(event.Event) error { wrote++; return nil })(event.Event{Kind: "skein.edge.forge.ticket_state"}); err != nil {
			t.Fatal(err)
		}
		if got := wrote == 1; got != row.writes {
			t.Errorf("skein %v, dry run %v: wrote %v, want %v", row.args, row.dry, got, row.writes)
		}
	}
}
