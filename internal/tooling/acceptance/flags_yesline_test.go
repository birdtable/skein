package acceptance

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

const yesLineRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 4

[agents]
hub   = { kind = "builder", repo = "me/tidy" }
other = { kind = "builder", reports_to = "hub", repo = "me/tidy" }
`

// lineMachine is a made-up machine with a roster in a folder of its own, and
// the folder a command runs in: the roster's, or with away another one, so
// that only --file leads to it.
type lineMachine struct {
	root, cwd string
	env       map[string]string
	away      bool
}

func newLineMachine(t *testing.T, away bool) lineMachine {
	t.Helper()
	dir, env, _ := grown(t)
	m := lineMachine{root: filepath.Join(dir, "fleet"), env: env, away: away}
	if away {
		m.root, m.cwd = filepath.Join(dir, "my fleet"), t.TempDir()
	} else {
		m.cwd = m.root
	}
	if err := os.MkdirAll(m.root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.root, "skein.toml"), []byte(yesLineRoster), 0o644); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m lineMachine) run(t *testing.T, args ...string) clitest.Result {
	t.Helper()
	if m.away {
		args = append(args, "--file", filepath.Join(m.root, "skein.toml"))
	}
	return clitest.RunIn(t, m.cwd, m.env, args...)
}

// effect is what a run left: every file under the roster's folder, and how
// many lines the ledger holds.
func (m lineMachine) effect(t *testing.T) (map[string]string, int) {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(m.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		files[strings.TrimPrefix(p, m.root)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files, len(lines(enginetest.Ledger(t, m.env, "tidy")))
}

// shellWords reads a line as a shell does for the words skein prints: bare
// words, single quotes, and a quote written as '\”.
func shellWords(line string) []string {
	var words []string
	var w strings.Builder
	in, quoted := false, false
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quoted && c == '\'':
			quoted = false
		case quoted:
			w.WriteByte(c)
		case c == '\'':
			quoted, in = true, true
		case c == '\\' && i+1 < len(line):
			i++
			w.WriteByte(line[i])
			in = true
		case c == ' ':
			if in {
				words, in = append(words, w.String()), false
				w.Reset()
			}
		default:
			w.WriteByte(c)
			in = true
		}
	}
	if in {
		words = append(words, w.String())
	}
	return words
}

// yesLine is the line a command that asks names where nobody can answer it.
func yesLine(t *testing.T, r clitest.Result) []string {
	t.Helper()
	_, line, ok := strings.Cut(r.Stderr, "nobody is here to answer: ")
	line, _, _ = strings.Cut(line, "\n")
	words := shellWords(strings.TrimSpace(line))
	if r.Code != ending.Code(ending.Usage) || !ok || len(words) < 2 || words[0] != "skein" || words[len(words)-1] != "--yes" {
		t.Fatalf("exit %d, want a usage error that names the line with --yes:\n%s", r.Code, r.Out())
	}
	return words
}

// A command that asks first, run with no terminal, changes nothing, ends on a
// usage error and names the line that answers in advance. That line is a
// promise to whoever pastes it: run as printed, it does what typing --yes by
// hand does, the same files and the same ledger lines, from the roster's
// folder and from another one, where only --file leads to the roster, in a
// folder whose name holds a space.
//
// What it costs when this fails: a removal goes ahead with nobody asked, or
// the pasted line errors or removes something else.
func TestTheYesLineACommandThatAsksNamesDoesWhatTypingYesDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		away bool
	}{
		{"the roster's folder", false},
		{"another folder", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			byHand, line := newLineMachine(t, c.away), newLineMachine(t, c.away)
			if r := byHand.run(t, "agent", "remove", "other", "--yes"); r.Code != 0 {
				t.Fatalf("remove --yes: exit %d:\n%s", r.Code, r.Out())
			}
			files, ledger := line.effect(t)
			words := yesLine(t, line.run(t, "agent", "remove", "other"))
			if after, n := line.effect(t); !reflect.DeepEqual(after, files) || n != ledger {
				t.Fatalf("a removal nobody answered changed something: %d ledger lines, were %d, files %v", n, ledger, slicesOfKeys(after))
			}
			if r := clitest.RunIn(t, line.cwd, line.env, words[1:]...); r.Code != 0 {
				t.Fatalf("the line %q: exit %d:\n%s", words, r.Code, r.Out())
			}
			wantFiles, wantLines := byHand.effect(t)
			gotFiles, gotLines := line.effect(t)
			if !reflect.DeepEqual(gotFiles, wantFiles) || gotLines != wantLines {
				t.Errorf("the line left %d ledger lines and files %v, typing --yes left %d and %v",
					gotLines, slicesOfKeys(gotFiles), wantLines, slicesOfKeys(wantFiles))
			}
		})
	}
}

func slicesOfKeys(m map[string]string) []string {
	return slices.Sorted(maps.Keys(m))
}
