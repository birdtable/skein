package repo

// The WSL note (#2742): docs/wsl.md exists, the README's install section
// links it, and every skein command it shows is in the command tree.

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

// subcommands are the words a command takes after its name.
func subcommands() map[string][]string {
	return map[string][]string{
		"config":   {"show", "diff"},
		"projects": {"list", "add", "forget"},
		"hook":     {"list"},
	}
}

// wslCommandsMissing is each "skein <word>" in doc whose word is no command,
// or whose second word is none of the command's subcommands.
func wslCommandsMissing(doc string) []string {
	known := map[string]bool{}
	for _, k := range names.Keys() {
		known[names.Expand("{"+k+"}")] = true
	}
	var bad []string
	for _, m := range skeinCommand.FindAllStringSubmatch(shown(doc), -1) {
		if !known[m[1]] {
			bad = append(bad, m[0])
			continue
		}
		if subs, ok := subcommands()[m[1]]; ok && m[2] != "" && !slices.Contains(subs, m[2]) {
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
	r, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	install, _, _ := strings.Cut(strings.SplitN(string(r), "## Installation", 2)[1], "\n## ")
	if !strings.Contains(install, "(docs/wsl.md)") {
		t.Error("the README's Installation section does not link docs/wsl.md")
	}
}

func TestTheWSLCommandCheckFindsARenamedCommand(t *testing.T) {
	t.Parallel()
	if got := wslCommandsMissing("run `skein docter` then\n\nskein view\nskein config show"); len(got) != 1 || !strings.Contains(got[0], "docter") {
		t.Errorf("got %q, want only skein docter", got)
	}
}
