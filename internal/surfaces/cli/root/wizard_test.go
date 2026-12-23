package root

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/tooling/ask"
)

// wizard runs argv in a fresh tree in dir, as a person at a terminal who
// answers each typed question and pick from replies, by its title, and says
// yes to every yes or no; it returns the questions asked, in order. A reply
// missing from replies is an empty line: the question's own default.
func wizard(t *testing.T, dir string, replies map[string]string, argv ...string) []string {
	t.Helper()
	return wizardSaying(t, dir, func(title string) (string, bool) {
		got, ok := replies[title]
		return got, ok
	}, argv...)
}

func wizardSaying(t *testing.T, dir string, reply func(title string) (string, bool), argv ...string) []string {
	t.Helper()
	t.Chdir(dir)
	p := &ask.Person{Yes: func(string) bool { return true }, Reply: reply}
	atTerminal(t, p)
	tree := newRoot("", "")
	tree.SetArgs(argv)
	tree.SetOut(new(strings.Builder))
	_ = tree.Execute() //nolint:errcheck // what was asked and written is the test
	return p.Asked()
}

// backingOut is init's asker that backs out at one question, as Escape does
// at a screen, which a question asked as lines can't; every other
// question it hands to the session.
type backingOut struct {
	cmd.InitAsker
	at    string
	asked *[]string
}

func (b backingOut) AskForText(title, description, initial string, check func(string) error) (string, bool) {
	if title == b.at {
		*b.asked = append(*b.asked, title)
		return "", false
	}
	return b.InitAsker.AskForText(title, description, initial, check)
}

func (b backingOut) Pick(title string, choices []look.Choice, flag string) (string, bool) {
	if title == b.at {
		*b.asked = append(*b.asked, title)
		return "", false
	}
	return b.InitAsker.Pick(title, choices, flag)
}

// Init at a terminal asks for the project, its repo and its team,
// each one no flag gave, and a yes to Apply? writes the roster the answers
// make; backing out of a question writes nothing and asks nothing more. In
// an agent's session it asks nothing, and the dry run is as it was.
//
// What it costs when this fails: a person types init's three flags from
// its help, or an agent's init waits on a question nobody answers.
func TestInitAsksWhatNoFlagGave(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "")
	answers := map[string]string{"The project's name": "tidy", "The repo": "me/tidy-app", "How many agents?": "3"}

	dir := t.TempDir()
	qs := wizard(t, dir, answers, "fleet", "init")
	if want := []string{"The project's name", "The repo", "How many agents?", "apply"}; !slices.Equal(qs, want) {
		t.Errorf("asked %v, want %v", qs, want)
	}
	body, err := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatalf("a yes wrote no skein.toml: %v", err)
	}
	for _, want := range []string{`"tidy"`, `"me/tidy-app"`, `kind = "lead"`, `kind = "e2e"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("skein.toml lacks %s:\n%s", want, body)
		}
	}

	dir = t.TempDir()
	if qs := wizard(t, dir, answers, "fleet", "init", "--name", "acme", "--agents", "1"); !slices.Equal(qs, []string{"The repo", "apply"}) {
		t.Errorf("with --name and --agents: asked %v", qs)
	}

	dir = t.TempDir()
	var backedOut []string
	was := initAsker
	initAsker = func() cmd.InitAsker { return backingOut{cmd.Console(), "The repo", &backedOut} }
	qs = wizard(t, dir, answers, "fleet", "init")
	initAsker = was
	if qs = append(qs, backedOut...); !slices.Equal(qs, []string{"The project's name", "The repo"}) {
		t.Errorf("backing out at the repo: asked %v", qs)
	}
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); err == nil {
		t.Error("backing out wrote skein.toml")
	}

	// a name the roster refuses is asked again, and the next good one taken
	dir = t.TempDir()
	names := []string{"Not A Name", "tidy"}
	qs = wizardSaying(t, dir, func(title string) (string, bool) {
		if title == "The project's name" && len(names) > 0 {
			got := names[0]
			names = names[1:]
			return got, true
		}
		got, ok := answers[title]
		return got, ok
	}, "fleet", "init")
	if want := []string{"The project's name", "The project's name", "The repo", "How many agents?", "apply"}; !slices.Equal(qs, want) {
		t.Errorf("a name the roster refuses: asked %v, want %v", qs, want)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "skein.toml")); err != nil || !strings.Contains(string(body), `"tidy"`) {
		t.Errorf("the good name after a refused one wrote %q (%v)", body, err)
	}

	t.Setenv("SKEIN_AGENT", "builder")
	dir = t.TempDir()
	if qs := wizard(t, dir, answers, "fleet", "init"); len(qs) != 0 {
		t.Errorf("in an agent's session: asked %v", qs)
	}
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); err == nil {
		t.Error("in an agent's session init wrote skein.toml without --apply")
	}
}
