package roster_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// Each crowding warning check gives, on the smallest tree that shows it,
// naming the file and line and the file the value belongs in. None fails
// the load: a crowded tree is a tidy-up, not a broken one.
//
// What it costs when this fails: the files grow back into one long file,
// or a value nobody reads sits there looking like it does something.
func TestCheckWarnsWhereAFileIsCrowded(t *testing.T) {
	t.Parallel()
	base := func() map[string]string {
		return map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"}
	}
	cases := []struct {
		name  string
		set   map[string]string
		want  string
		quiet bool // the case shows nothing is warned
	}{
		{"a file over 40 lines of keys", map[string]string{"kinds/builder.toml": strings.Repeat("\n# note\n", 30) + manyKeys(41)},
			"kinds/builder.toml: 41 lines of keys, more than 40: a kind this long is two kinds", false},
		{"comments and blanks are not crowding", map[string]string{"kinds/builder.toml": strings.Repeat("# note\n\n", 60) + "model = \"opus\"\n"},
			"", true},
		{"a kind repeating the project's default", map[string]string{"skein.toml": smallRoster + "[defaults]\neffort = \"medium\"\n", "kinds/builder.toml": "effort = \"medium\"\n"},
			`kinds/builder.toml:1: effort = "medium" is what skein.toml:11 already gives: remove it`, false},
		{"an agent repeating its kind", map[string]string{"kinds/builder.toml": "model = \"sonnet\"\n", "agents/builder-2.toml": "model = \"sonnet\"\n"},
			`agents/builder-2.toml:1: model = "sonnet" is what kinds/builder.toml:1 already gives: remove it`, false},
		{"the project restating skein's own default", map[string]string{"skein.toml": smallRoster + "[runtime.claude]\nremote_control = true\n"},
			`skein.toml:11: remote_control = true is what skein's default already gives: remove it`, false},
		{"a default every agent sets for itself", map[string]string{"skein.toml": smallRoster + "[defaults]\nmodel = \"opus\"\n", "kinds/builder.toml": "model = \"sonnet\"\n", "kinds/orchestrator.toml": "model = \"fable\"\n"},
			"skein.toml:11: model is set but unused: every agent's kind or own file sets it", false},
		{"a kind value every agent of it sets", map[string]string{"kinds/builder.toml": "effort = \"low\"\n", "agents/builder-2.toml": "effort = \"high\"\n", "agents/builder-3.toml": "effort = \"max\"\n"},
			"kinds/builder.toml:1: effort is set but unused: every agent of kind builder sets its own", false},
		{"a kind nothing reads", map[string]string{"kinds/spare.toml": "model = \"opus\"\n"},
			"kinds/spare.toml: no agent is of kind spare and it has no max for skein agent run, so nothing reads it", false},
		{"a throwaway kind is read by run", map[string]string{"kinds/scout.toml": "max = 2\n"},
			"", true},
		{"a ceiling no stricter than the machine's", map[string]string{"machine.toml": "[defaults]\ncontext_max = 300_000\n", "kinds/builder.toml": "context_max = 400_000\n"},
			"kinds/builder.toml:1: context_max 400,000 is set but unused: machine.toml:2 already holds it to 300,000", false},
		{"a status timeout past what a status read takes", map[string]string{"machine.toml": "[git]\nstatus_timeout = \"20s\"\n"},
			"machine.toml:2: git.status_timeout is 20s, and a git status read is ended at 10s: it is read as 10s", false},
		{"a status timeout within it", map[string]string{"machine.toml": "[git]\nstatus_timeout = \"10s\"\n"},
			"", true},
		{"a lane with a name the roster lacks", map[string]string{"skein.toml": smallRoster + "[lanes]\nreview = [\"hub\", \"builder-2\", \"builder-4\"]\n"},
			`skein.toml:11: lanes.review: "builder-4" is no agent on the roster (did you mean "builder-`, false},
		{"a lane that joins nobody", map[string]string{"skein.toml": smallRoster + "[lanes]\nreview = [\"hub\", \"zzzzzzzz\"]\n"},
			`skein.toml:11: lanes.review: "zzzzzzzz" is no agent on the roster; it joins nobody, as a lane needs two of the roster's agents`, false},
		{"a lane of one agent twice", map[string]string{"skein.toml": smallRoster + "[lanes]\nreview = [\"hub\", \"hub\"]\n"},
			`skein.toml:11: lanes.review: "hub" is named twice; it joins nobody`, false},
		{"a lane of two agents", map[string]string{"skein.toml": smallRoster + "[lanes]\nreview = [\"hub\", \"builder-2\"]\n"},
			"", true},
		{"a scratch limit of no files", map[string]string{"machine.toml": "[guards]\nscratch_warn_files = 0\n"},
			"machine.toml:2: guards.scratch_warn_files is 0, and a limit is 1 or more: it is read as 200000", false},
		{"a scratch limit below no bytes", map[string]string{"machine.toml": "[guards]\nscratch_warn_bytes = -5\n"},
			"machine.toml:2: guards.scratch_warn_bytes is -5, and a limit is 1 or more: it is read as 2147483648", false},
		{"scratch limits of 1 and up", map[string]string{"machine.toml": "[guards]\nscratch_warn_bytes = 1\nscratch_warn_files = 50_000\n"},
			"", true},
		{"two agents of a kind setting one value", map[string]string{"agents/builder-2.toml": "model = \"sonnet\"\n", "agents/builder-3.toml": "model = \"sonnet\"\n"},
			`agents/builder-2.toml:1: model = "sonnet" is set by builder-2 and builder-3, each for itself: it belongs in kinds/builder.toml`, false},
		{"two agents of a kind setting different values", map[string]string{"agents/builder-2.toml": "model = \"sonnet\"\n", "agents/builder-3.toml": "model = \"opus\"\n"},
			"", true},
		{"a start prompt that is instructions", map[string]string{"agents/builder-2.toml": "start_prompt = \"" + strings.Repeat("read this. ", 30) + "\"\n"},
			"agents/builder-2.toml:1: start_prompt is 330 characters: instructions belong in agents/builder-2.md", false},
		{"instructions past Claude's hook cap", map[string]string{"skein.md": strings.Repeat("x", 6000), "kinds/builder.md": strings.Repeat("y", 7000)},
			"kinds/builder.md: builder-2's instructions are 13,000 characters together, more than the 10,000 the brief can carry", false},
		{"a one-agent project is never told to split", map[string]string{"skein.toml": string(roster.Starter("tidy", "0.1", "me/tidy"))},
			"", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := base()
			maps.Copy(files, c.set)
			tr := mustTree(t, files)
			ws := slices.DeleteFunc(tr.Warnings(), func(w roster.Warning) bool { return w.Inert }) // an inert key is named until its release
			if c.quiet {
				if len(ws) > 0 {
					t.Errorf("warned: %v", ws)
				}
				return
			}
			if !hasWarning(tr, c.want) {
				t.Errorf("want %q, got %v", c.want, ws)
			}
		})
	}
}

// manyKeys is an allow list of n lines of keys in all: the opening line,
// n-2 rules and the closing bracket.
func manyKeys(n int) string {
	var b strings.Builder
	b.WriteString("allow = [\n")
	for i := range n - 2 {
		b.WriteString("  \"Bash(x" + strings.Repeat("y", i) + ")\",\n")
	}
	b.WriteString("]\n")
	return b.String()
}

// B-104: skein.toml is crowded only by what could live in another file.
// A 22-agent roster in five teams, with its phases, gate and runs, is
// all skein.toml's, and is not warned about. A [defaults] past MaxLines
// is.
//
// What it costs when this fails: check nags every big correct roster, so
// nobody reads its warnings, or a [defaults] that has grown into every
// kind's settings goes quiet.
func TestOnlyWhatCouldMoveCrowdsSkeinToml(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 8\n\n[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n\n")
	b.WriteString("[states.building]\nroles = [\"*\"]\nrepos = [\"*\"]\n\n[states.paused]\nroles = [\"orchestrator\"]\nrepos = []\n\n")
	b.WriteString("[rules.irreversible]\ntags = [\"bash:git push *\"]\n\n[runs]\nrepo = \"acme/hq\"\ndir = \"docs/runs\"\ntiers = [\"race\"]\n\n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&b, "[teams.t%d]\nshare = 0.2\nlead = \"lead-%d\"\n\n", i, i)
	}
	b.WriteString("[defaults]\neffort = \"medium\"\nmcp = []\n\n[agents]\nhub = { kind = \"orchestrator\", repo = \"acme/hq\" }\n")
	n := 1
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&b, "lead-%d = { kind = \"lead\", team = \"t%d\", reports_to = \"hub\", repo = \"acme/shop\" }\n", i, i)
		n++
		builders := 3
		if i == 1 {
			builders = 4
		}
		for j := 1; j <= builders; j++ {
			fmt.Fprintf(&b, "builder-%d-%d = { kind = \"builder\", team = \"t%d\", reports_to = \"lead-%d\", repo = \"acme/shop\" }\n", i, j, i, i)
			n++
		}
	}
	big := b.String()
	if lines := len(strings.FieldsFunc(big, func(r rune) bool { return r == '\n' })); n != 22 || lines <= roster.MaxLines {
		t.Fatalf("the smallRoster is %d agents in %d lines of keys: the case needs 22 in more than %d", n, lines, roster.MaxLines)
	}
	kinds := map[string]string{"kinds/builder.toml": "model = \"sonnet\"\n", "kinds/lead.toml": "model = \"opus\"\n", "kinds/orchestrator.md": "x\n"}
	with := func(skein string) map[string]string {
		files := map[string]string{"skein.toml": skein}
		maps.Copy(files, kinds)
		return files
	}
	if ws := mustTree(t, with(big)).Warnings(); len(ws) > 0 {
		t.Errorf("a big correct smallRoster warned: %v", ws)
	}

	if tr := mustTree(t, with(strings.Replace(big, "[defaults]\n", "[defaults]\n"+manyKeys(40), 1))); !hasWarning(tr, "skein.toml: 43 lines of settings, more than 40: [defaults] is what every agent takes, and the rest belongs in its kind, kinds/<kind>.toml") {
		t.Errorf("a long [defaults]: %v", tr.Warnings())
	}
}
