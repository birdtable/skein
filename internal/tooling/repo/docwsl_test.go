package repo

// The WSL note: docs/wsl.md exists, the install page links it, the README
// links the install page, and every skein command it shows is in the command tree.

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
)

// code is a fenced block or a code span, the places a command is shown.
var code = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")

// skeinCommand is a command the note shows: "skein" and its first words.
var skeinCommand = regexp.MustCompile(`\bskein ([a-z][a-z-]*)(?: ([a-z][a-z-]*))?`)

// shown is the text of doc's code, where a command is shown.
func shown(doc string) string { return strings.Join(code.FindAllString(doc, -1), "\n") }

// wslCommandsMissing is each "skein <words>" in doc whose words start no
// command and are no noun.
func wslCommandsMissing(doc string) []string {
	nouns := []string{names.Fleet, names.Agent, names.Team, names.Kind, names.Engine, names.Data, names.Job, names.Log, names.Hook}
	var bad []string
	for _, m := range skeinCommand.FindAllStringSubmatch(shown(doc), -1) {
		words := strings.Fields(m[1] + " " + m[2])
		if names.Typed(words) == "" && (len(words) > 1 || !slices.Contains(nouns, words[0])) {
			bad = append(bad, m[0])
		}
	}
	return bad
}

// What it costs when this fails: a Windows user follows the note to a
// command that was renamed, or to a page that is not linked from where they
// install.
func TestTheWSLNoteIsLinkedAndNamesRealCommands(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	b, err := os.ReadFile(filepath.Join(root, "docs", "wsl.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if len(skeinCommand.FindAllString(shown(doc), -1)) == 0 {
		t.Fatal("the note shows no skein command, so this checked nothing")
	}
	if bad := wslCommandsMissing(doc); len(bad) > 0 {
		t.Errorf("docs/wsl.md shows commands skein does not have: %q", bad)
	}
	for page, link := range map[string]string{"README.md": "(docs/install.md)", "docs/install.md": "(wsl.md)"} {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(page)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), link) {
			t.Errorf("%s does not link %s", page, link)
		}
	}
}

func TestTheWSLCommandCheckFindsARenamedCommand(t *testing.T) {
	t.Parallel()
	if got := wslCommandsMissing("run `skein docter` then\n\nskein view\nskein agent show, and `skein agent show hub`"); len(got) != 1 || !strings.Contains(got[0], "docter") {
		t.Errorf("got %q, want only skein docter", got)
	}
}
