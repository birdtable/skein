package acceptance

import (
	"bufio"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

const applyLineRoster = `project  = "tidy"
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
	if err := os.WriteFile(filepath.Join(m.root, "skein.toml"), []byte(applyLineRoster), 0o644); err != nil {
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
// many lines the ledgers under the state folder hold.
func (m lineMachine) effect(t *testing.T) (map[string]string, int) {
	t.Helper()
	files, lines := map[string]string{}, 0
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
	filepath.WalkDir(m.env["XDG_STATE_HOME"], func(p string, d fs.DirEntry, err error) error {
		if f, e := os.Open(p); err == nil && !d.IsDir() && d.Name() == "runs.jsonl" && e == nil {
			defer f.Close()
			for s := bufio.NewScanner(f); s.Scan(); lines++ {
			}
		}
		return nil
	})
	return files, lines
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

// finalLine is the last line of out that holds something.
func finalLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// The line a dry run ends on is the promise R1 makes to a person who pastes
// it: run as printed, it does what typing --apply by hand does, the same
// files and the same ledger lines. It holds for a plain name, a word
// with a space, one with a quote, one that begins with a dash, a flag given
// twice, and from another folder, where only --file leads to the roster.
//
// Not rows: an agent name that begins with a dash (every command refuses it
// before a line is printed), --project (it names a registered project, which
// only setup registers) and the commands whose dry run ends otherwise.
//
// What it costs when this fails: the pasted line errors, or does something
// other than what the plan showed.
func TestTheApplyLineADryRunEndsOnDoesWhatTypingApplyDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		args []string
		away bool
	}{
		{"a plain name", []string{"remove", "other"}, false},
		{"a rename", []string{"rename", "other", "other2"}, false},
		{"a word with a space", []string{"add", "e2e", "--kind", "e2e", "--summary", "keeps the gate green"}, false},
		{"a word with a quote", []string{"add", "e2e", "--kind", "e2e", "--summary", "it's mine"}, false},
		{"a word that begins with a dash", []string{"add", "e2e", "--kind", "e2e", "--summary", "-x"}, false},
		{"a flag given twice", []string{"add", "e2e", "--kind", "e2e", "--summary", "first", "--summary", "second one"}, false},
		{"another folder", []string{"add", "e2e", "--kind", "e2e", "--summary", "from afar"}, true},
		{"another folder, a rename", []string{"rename", "other", "other2"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			byHand, line := newLineMachine(t, c.away), newLineMachine(t, c.away)
			if r := byHand.run(t, append(c.args[:len(c.args):len(c.args)], "--apply")...); r.Code != 0 {
				t.Fatalf("%v --apply: exit %d:\n%s", c.args, r.Code, r.Out())
			}
			dry := line.run(t, c.args...)
			words := shellWords(finalLine(dry.Stdout))
			if dry.Code != 0 || len(words) < 2 || words[0] != "skein" || words[len(words)-1] != "--apply" {
				t.Fatalf("%v: exit %d, want a dry run ending on its --apply line:\n%s", c.args, dry.Code, dry.Out())
			}
			if r := clitest.RunIn(t, line.cwd, line.env, words[1:]...); r.Code != 0 {
				t.Fatalf("the line %q: exit %d:\n%s", words, r.Code, r.Out())
			}
			wantFiles, wantLines := byHand.effect(t)
			gotFiles, gotLines := line.effect(t)
			if !reflect.DeepEqual(gotFiles, wantFiles) || gotLines != wantLines {
				t.Errorf("%v: the line left %d ledger lines and files %v, typing --apply left %d and %v",
					c.args, gotLines, slicesOfKeys(gotFiles), wantLines, slicesOfKeys(wantFiles))
			}
		})
	}
}

func slicesOfKeys(m map[string]string) []string {
	return slices.Sorted(maps.Keys(m))
}
