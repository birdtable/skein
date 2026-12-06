package read

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// #1832: two [[hook]] blocks are read with all eight keys and their lines,
// at project, kind and agent level, each file as its level shows it; a hook
// that leaves mode out is closed, and nothing is a finding.
//
// What it costs when this fails: a team's hook is read without its records,
// scope or budget, and runs where it should not, or writes what it may not.
func TestHooks(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/hooks.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ level, show string }{
		{Project, "skein.toml"},
		{Kind, "kinds/builder.toml"},
		{Agent, "agents/builder-2.toml"},
	} {
		hooks, finds, err := Hooks(c.level, c.show, src)
		if err != nil {
			t.Errorf("%s: %v", c.level, err)
			continue
		}
		at := func(line int) Source { return Source{Level: c.level, File: c.show, Line: line} }
		want := []Hook{{
			Name: "ticket-scope", At: at(4), On: "tool.before",
			Run: []string{"scripts/scope-check", "--ticket"}, Mode: ModeClosed, Timeout: 5 * time.Second,
			Budget: HookBudget{Tokens: 2000, Ms: 500}, Records: []string{"acme.scope_checked"}, Scope: []string{"builder", "hub"},
			Sources: map[string]Source{
				KeyName: at(5), KeyOn: at(6), KeyRun: at(7), KeyMode: at(8),
				KeyTimeout: at(9), KeyBudget: at(10), KeyRecords: at(11), KeyScope: at(12),
			},
		}, {
			Name: "reconcile", At: at(14), On: "standdown.unsaved", Run: []string{"bin/reconcile"}, Mode: ModeOpen,
			Sources: map[string]Source{KeyName: at(15), KeyOn: at(16), KeyRun: at(17), KeyMode: at(20)},
		}}
		if !reflect.DeepEqual(hooks, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.level, hooks, want)
		}
		if len(finds) != 0 {
			t.Errorf("%s: findings %v", c.level, finds)
		}
	}
	if _, _, err := Hooks("machine", "machine.toml", src); err == nil || !strings.Contains(err.Error(), "project, kind, agent") {
		t.Errorf("a level hooks are not read at: %v", err)
	}
}

// #1832: a ninth key, and a value of the wrong shape, are findings at their
// lines, and the hook is read without them; a hook with no name, on or run,
// or one whose name an earlier hook took, is a finding and is not read; a
// roster with no hooks reads none; a file TOML cannot parse is an error
// naming its line.
//
// What it costs when this fails: a typo in a hook is dropped quietly, or a
// hook that can run nothing is read as one that allows everything.
func TestHooksFindings(t *testing.T) {
	t.Parallel()
	src := `[[hook]]
name = "a"
on = "tool.before"
run = ["bin/a"]
scopes = ["hub"]
budget = { tokens = 0, seconds = 3 }

[[hook]]
name = "b"
on = "Tool Before"
run = "bin/b --x"

[[hook]]
name = "a"
on = "tool.before"
run = ["bin/a2"]
records = ["reconciled"]
timeout = "soon"
mode = "loud"
`
	hooks, finds, err := Hooks(Kind, "kinds/builder.toml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(hooks) != 1 || hooks[0].Name != "a" || hooks[0].Run[0] != "bin/a" || hooks[0].Budget != (HookBudget{}) {
		t.Errorf("hooks %+v, want the first a alone, with no budget", hooks)
	}
	want := []string{
		"kinds/builder.toml:5: hook a.scopes: a hook holds no key scopes; its keys are name, on, run, mode, timeout, budget, records, scope. Did you mean scope?",
		"kinds/builder.toml:6: hook a.budget: a budget holds no key seconds; its keys are tokens, ms",
		"kinds/builder.toml:8: hook b is not read: it has no on, run, which every hook gives",
		`kinds/builder.toml:10: hook b.on: an event word in quotes, such as "tool.before"`,
		`kinds/builder.toml:11: hook b.run: a list, not one string: no shell reads it, so give the program and each argument, such as ["scripts/scope-check", "--ticket"]`,
		`kinds/builder.toml:14: hook a is not read: an earlier hook of this file has its name; give each hook a name of its own`,
		`kinds/builder.toml:17: hook a.records: "reconciled" is no event kind: a list of event kinds, such as "acme.reconciled"`,
		`kinds/builder.toml:18: hook a.timeout: a duration in quotes, such as "5s"`,
		`kinds/builder.toml:19: hook a.mode: "closed" or "open"`,
	}
	var got []string
	for _, f := range finds {
		got = append(got, f.String())
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if hooks, finds, err := Hooks(Project, "skein.toml", []byte("name = \"acme\"\n")); hooks != nil || finds != nil || err != nil {
		t.Errorf("no hooks: %v %v %v", hooks, finds, err)
	}
	if _, finds, _ := Hooks(Project, "skein.toml", []byte("[hook]\nname = \"a\"\n")); len(finds) != 1 || !strings.Contains(finds[0].Text, "[[hook]]") {
		t.Errorf("[hook] as one table: %v", finds)
	}
	if _, _, err := Hooks(Agent, "agents/hub.toml", []byte("[[hook]]\nrun = [\n")); err == nil || !strings.HasPrefix(err.Error(), "agents/hub.toml:") {
		t.Errorf("a broken file: %v", err)
	}
}

// #1832: whatever bytes a roster holds, Hooks returns hooks, findings or an
// error and never panics, and every hook it returns can run: a name, an
// event and a program. The seeds run in every go test; go test -fuzz
// FuzzHooks looks further, as skein.toml's other readers are fuzzed.
//
// What it costs when this fails: skein check panics on a typo in a hook, or
// the guard is handed a hook with nothing to run.
func FuzzHooks(f *testing.F) {
	src, err := os.ReadFile("testdata/hooks.toml")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(src)
	f.Add([]byte("[[hook]]\nname = \"a\"\non = \"tool.before\"\nrun = []\nbudget = { tokens = -1 }\n"))
	f.Add([]byte("hook = 3\n"))
	f.Add([]byte("hook = [1, \"x\"]\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		hooks, _, err := Hooks(Project, "skein.toml", b)
		if err != nil {
			return
		}
		for _, h := range hooks {
			if h.Name == "" || h.On == "" || len(h.Run) == 0 || h.Run[0] == "" {
				t.Fatalf("a hook read with nothing to run: %+v\n%s", h, b)
			}
		}
	})
}
