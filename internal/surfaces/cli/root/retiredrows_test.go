package root

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// typed is a row's old name as a person types it, each word in angle brackets
// a name.
func typed(old string) []string {
	words := strings.Fields(strings.NewReplacer("<name>", "hub", "<team>", "core").Replace(old))
	if old == retired.Apply {
		return []string{"agent", "stop", "hub", old}
	}
	if strings.HasPrefix(old, "--") {
		return append([]string{"agent"}, words[0], "acme")
	}
	if last := words[len(words)-1]; last == "--fleet" || last == "--name" {
		return append(words, "acme")
	}
	return words
}

// Every command and flag the table retires is unknown to this build, exit 2
// and nothing run, and what replaces it is a command or a flag that is not.
// --apply alone is refused by name.
//
// What it costs when this fails: an old name acts under its old meaning, or
// fleet check sends a person from one name that is refused to another.
func TestEveryRetiredNameIsUnknown(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	tree := newRoot("", "")
	n := 0
	for _, r := range retired.All() {
		if r.New != "" && (r.Kind == retired.Command || r.Kind == retired.Flag && !strings.HasPrefix(r.New, "--")) {
			if why := checkLine(tree, "skein "+r.New); why != "" {
				t.Errorf("%s is now %s, which is not one: %s", r.Old, r.New, why)
			}
		}
		if r.Kind != retired.Command && r.Kind != retired.Flag || r.Old == "hook floor" { // one runtime's hook, with no event
			continue
		}
		n++
		want := "unknown "
		if r.Old == retired.Apply {
			want = r.Line()
		}
		out, errOut, code := runStreams(t, typed(r.Old))
		if code != 2 || !strings.Contains(out+errOut, want) {
			t.Errorf("skein %s: exit %d, want 2 and %q\n%s%s", strings.Join(typed(r.Old), " "), code, want, out, errOut)
		}
	}
	if n < 40 {
		t.Fatalf("%d rows tried, so this proves little", n)
	}
}

// A line that starts with no command of skein's is answered with that word and
// what it may stand for, once each, not with the flag that came with it.
//
// What it costs when this fails: skein stop --all says --all is unknown, and a
// person takes the flag out and types stop again.
func TestAnUnknownCommandIsNamedBeforeItsFlag(t *testing.T) { //nolint:paralleltest // as above
	for line, want := range map[string]string{
		"up --watch":               `unknown command "up" for "skein". Did you mean fleet start?`,
		"park hub --json":          `unknown command "park" for "skein". Did you mean agent pause?`,
		"stop --all":               `unknown command "stop" for "skein". Did you mean agent stop or engine stop or fleet stop or job stop?`,
		"lead core --team x":       `unknown command "lead" for "skein". Did you mean team update --lead?`,
		"tui --frob":               `unknown command "tui" for "skein"` + "\n",
		"team core --lead hub":     `unknown command "core" for "skein team"`,
		"agent --frob":             "unknown flag: --frob",
		"agent --project acme":     "unknown flag: --project",
		"engine stop --park-first": "unknown flag: --park-first",
	} {
		if out, errOut, code := runStreams(t, strings.Fields(line)); code != 2 || !strings.Contains(out+errOut, want) {
			t.Errorf("skein %s: exit %d, want 2 and %q\n%s%s", line, code, want, out, errOut)
		}
	}
}

// SKEIN_PROJECT with no SKEIN_FLEET is refused with the table's line, a
// person's and an agent's alike, and beside a SKEIN_FLEET it is nothing.
//
// What it costs when this fails: a person's old setting is read past, and the
// command acts on the folder's fleet and not on the one they named.
func TestTheOldVariableIsRefused(t *testing.T) {
	t.Setenv("SKEIN_PROJECT", "acme")
	want, _ := retired.Find(retired.Env, "SKEIN_PROJECT")
	for _, c := range []struct {
		agent, fleet string
		refused      bool
	}{{"", "", true}, {"hub", "", true}, {"hub", "acme", false}, {"", "acme", false}} {
		t.Setenv("SKEIN_FLEET", c.fleet)
		t.Setenv("SKEIN_AGENT", c.agent)
		out, _, code := runStreams(t, []string{"agent"})
		if got := code == 2 && strings.Contains(out, want.Line()); got != c.refused {
			t.Errorf("agent %q, SKEIN_FLEET %q: refused %v, want %v: exit %d\n%s", c.agent, c.fleet, got, c.refused, code, out)
		}
	}
}
