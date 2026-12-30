package root

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/app/renamed"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// invocation is `skein` and what follows it on a line of code: inside
// backticks, or a line of a fenced block, up to what ends a command.
var (
	inline = regexp.MustCompile("`(skein [^`]*)`")
	fence  = regexp.MustCompile("(?s)```([a-z]*)\n(.*?)```")
	inLine = regexp.MustCompile(`(?:^|[\s;&|(]|\$ )(skein(?: [^#;&|<>)]*)?)`)
)

// invocations are the skein command lines in a Markdown file, with the
// line each is on.
func invocations(md string) map[int][]string {
	out := map[int][]string{}
	add := func(at int, s string) {
		s = strings.TrimSpace(s)
		if s != names.Tool && !strings.HasPrefix(s, names.Tool+" ") || strings.HasPrefix(s, names.Tool+" (") {
			return // skein (builder-2, …): a note skein signs, not a command
		}
		out[at] = append(out[at], s)
	}
	lineAt := func(off int) int { return strings.Count(md[:off], "\n") + 1 }
	for _, m := range fence.FindAllStringSubmatchIndex(md, -1) {
		if lang := md[m[2]:m[3]]; lang != "" && lang != "bash" && lang != "sh" && lang != "shell" && lang != "console" {
			continue // a roster, a payload: skein there is a key or a word
		}
		body := md[m[4]:m[5]]
		for i, l := range strings.Split(body, "\n") {
			l, _, _ = strings.Cut(l, " #") // a comment says skein in words
			for _, c := range inLine.FindAllStringSubmatch(l, -1) {
				add(lineAt(m[4])+i, c[1])
			}
		}
	}
	prose := fence.ReplaceAllStringFunc(md, func(s string) string { return strings.Repeat("\n", strings.Count(s, "\n")) })
	for _, m := range inline.FindAllStringSubmatchIndex(prose, -1) {
		add(lineAt(m[2]), prose[m[2]:m[3]])
	}
	return out
}

// checkLine is "" when line is a command of tree with flags it takes, and
// what is wrong otherwise. Words after the command are its arguments, and
// a placeholder such as NAME or <agent> is one; -- ends the flags.
func checkLine(tree *cobra.Command, line string) string {
	words := strings.Fields(line)[1:]
	c := tree
	i := 0
	for ; i < len(words); i++ {
		w := words[i]
		if strings.HasPrefix(w, "-") {
			break
		}
		sub, _, err := c.Find([]string{w})
		if err != nil || sub == c {
			break
		}
		c = sub
	}
	if c == tree && i < len(words) && !strings.HasPrefix(words[i], "-") && !argWord(words[i]) {
		return "no command " + words[i]
	}
	for _, w := range words[i:] {
		if w == "--" {
			break
		}
		if !strings.HasPrefix(w, "--") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(w, "--"), "=")
		name = strings.Trim(name, ".,:`'\"")
		if name == "" {
			continue
		}
		if c.Flags().Lookup(name) == nil && c.InheritedFlags().Lookup(name) == nil && name != "help" {
			return c.CommandPath() + " has no --" + name
		}
	}
	return ""
}

var placeholderWord = regexp.MustCompile(`^(<.*>|[A-Z][A-Z_|.\[\]]*|\[.*\]|\.\.\.|…)$`)

func argWord(w string) bool { return placeholderWord.MatchString(w) }

// Every `skein …` in the README and the docs a person follows is a command
// this build has, with flags it takes (the live matrix's M-24): the README
// listed built commands as not built, and docs drift from --help unless
// something reads both.
//
// What it costs when this fails: a person copies a line from the README and
// gets "unknown command" or "unknown flag".
func TestTheDocsCommandsAreSkeinsOwn(t *testing.T) {
	tree := newRoot("", "")
	seen := 0
	// documented are the files a person follows to use skein. The design docs
	// are left out.
	documented := []string{"README.md", "AGENTS.md", "CONTRIBUTING.md", "docs/commands.md", "docs/configuration.md", "docs/how-it-works.md", "docs/extending.md", "internal/README.md"}
	for _, f := range documented {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", f))
		if err != nil {
			t.Fatal(err)
		}
		// the one section that says the old names, beside the new
		from, to := section(string(b), "## Names 0.6 changed")
		for at, lines := range invocations(string(b)) {
			if at >= from && at < to {
				continue
			}
			for _, l := range lines {
				seen++
				if why := checkLine(tree, l); why != "" {
					t.Errorf("%s:%d: `%s`: %s", f, at, l, why)
				}
			}
		}
	}
	if seen < 20 {
		t.Fatalf("read %d skein lines in the docs, so this proves little", seen)
	}
}

// section is the lines of md from the one that is head to the next heading of
// its level, and 0 and 0 where it has none.
func section(md, head string) (from, to int) {
	for i, l := range strings.Split(md, "\n") {
		switch {
		case from == 0 && strings.TrimSpace(l) == head:
			from = i + 1
		case from > 0 && strings.HasPrefix(l, "## "):
			return from, i + 1
		}
	}
	if from == 0 {
		return 0, 0
	}
	return from, strings.Count(md, "\n") + 2
}

// No page of the docs types a name 0.6 retired, but the section that lists
// them beside today's.
//
// What it costs when this fails: a person copies a line from the docs and is
// refused, by the release the docs came with.
func TestTheDocsTypeNoRetiredName(t *testing.T) {
	t.Parallel()
	top := filepath.Join("..", "..", "..", "..")
	pages, err := filepath.Glob(filepath.Join(top, "docs", "*.md"))
	if err != nil || len(pages) < 10 {
		t.Fatalf("%d pages in docs: %v", len(pages), err)
	}
	for _, p := range append(pages, filepath.Join(top, "README.md"), filepath.Join(top, "AGENTS.md")) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		from, to := section(string(b), "## Names 0.6 changed")
		for _, f := range renamed.In(p, b) {
			// SKEIN_PROJECT is still in every session, and the docs say so
			if only := len(f.Names) == 1 && f.Names[0].Kind == retired.Env; !only && (f.Line < from || f.Line >= to) {
				t.Errorf("%s:%d: %s", p, f.Line, f.Says())
			}
		}
	}
}

// The checker refuses what it is for: a command that is not one, a flag a
// command lacks, and takes placeholders and arguments.
func TestTheDocsCheckerFindsWhatItLooksFor(t *testing.T) {
	tree := newRoot("", "")
	for _, bad := range []string{"skein sapwn builder", "skein agent stop --everyone", "skein fleet check --explain", "skein agent show --nope x", "skein agent start <name> --apply"} {
		if checkLine(tree, bad) == "" {
			t.Errorf("%q was let through", bad)
		}
	}
	for _, ok := range []string{"skein", "skein agent", "skein agent add NAME --kind KIND", "skein agent start <name>", "skein job heavy-test -- npm test --watch", "skein agent show builder-2 --json", "skein fleet check --file ../fleet/skein.toml"} {
		if why := checkLine(tree, ok); why != "" {
			t.Errorf("%q: %s", ok, why)
		}
	}
	got := invocations("run `skein fleet start --watch` then\n\n```bash\nskein agent   # each skein agent\n$ skein fleet start -n | head\n```\n```toml\nskein = \"0.1\"\n```\n`skein (hub, 2m): done`\n")
	if len(got) != 3 || got[1][0] != "skein fleet start --watch" || got[4][0] != "skein agent" || got[5][0] != "skein fleet start -n" {
		t.Errorf("invocations: %v", got)
	}
}
