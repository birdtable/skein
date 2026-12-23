package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// configSetBuilt is whether skein config set exists. Once it is built on the apply path, this turns true and the
// cases that run the command hold it. Until then they skip, and what holds
// today runs: the fixture is a file check takes, and check's words for each
// refusal are the ones a set must give.
const configSetBuilt = false

// setRoster is one builder whose own file, testdata/config-set's, sets
// its model and effort.
const setRoster = `fleet    = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 2

[agents]
builder-2 = { kind = "builder", repo = "me/tidy" }
`

// A setRefusal is a value or a key builder-2's file does not take, as a set
// would be asked for it, the line check reads when the file holds it, and
// check's words for it.
type setRefusal struct{ key, value, line, words string }

// setRefusals are a value the key table refuses and a key that is a kind's.
func setRefusals() []setRefusal {
	return []setRefusal{
		{"effort", "huge", `effort = "huge"`, `effort "huge" is not one of low, medium, high, xhigh, max`},
		{"max", "3", `max = 3`, "max is a kind's: set it in kinds/builder.toml"},
	}
}

// needsSet skips a case that runs config set until it is built.
func needsSet(t *testing.T) {
	t.Helper()
	if !configSetBuilt {
		t.Skip("skein config set is not built; configSetBuilt turns true with it") //nolint:forbidigo // tests.admission.5: the contract waits on the command, and the skip names it
	}
}

// setMachine is a tidy project on setRoster with builder-2's file in
// place, the file's path, its bytes and a run.
func setMachine(t *testing.T) (string, []byte, func(args ...string) clitest.Result) {
	t.Helper()
	dir, _, run := grown(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join("testdata", "config-set", "agents", "builder-2.toml"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "agents", "builder-2.toml")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string][]byte{filepath.Join(dir, "skein.toml"): []byte(setRoster), file: b} {
		if err := os.WriteFile(path, text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return file, b, run
}

// unchanged fails t when file no longer holds was.
func unchanged(t *testing.T, file string, was []byte, after string) {
	t.Helper()
	if now, err := os.ReadFile(file); err != nil || string(now) != string(was) {
		t.Errorf("%s wrote builder-2's file:\n%s\nwas:\n%s", after, now, was)
	}
}

// setLine is text with key's line made line, by hand, as a set would make
// it: in place where text sets key, else at its end.
func setLine(text, key, line string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, key+" = ") {
			lines[i] = line
			return strings.Join(lines, "\n")
		}
	}
	return text + line + "\n"
}

// config set edits one key of an agent's file through R1: a dry run prints
// the line it would change and writes nothing, --apply writes that line
// alone and keeps the file's comments, a value the key table refuses is
// refused in check's words, and a key the file does not take is refused
// naming where it goes (#289).
//
// What it costs when this fails: reshaping a fleet is hand edits of kind and
// agent files again, or a set that writes on a dry run, drops the comments
// a person wrote, or leaves a file check refuses.
func TestConfigSet(t *testing.T) {
	t.Parallel()
	t.Run("check takes the file and refuses what a set must", func(t *testing.T) {
		t.Parallel()
		file, was, run := setMachine(t)
		if r := run("fleet", "check"); r.Code != 0 || strings.Contains(r.Out(), "warning") {
			t.Fatalf("check of testdata/config-set: exit %d:\n%s", r.Code, r.Out())
		}
		if r := run("agent", "show", "builder-2"); r.Code != 0 || !strings.Contains(flat(r.Out()), "model vendor-a agents/builder-2.toml:6") {
			t.Errorf("config show reads the model from another file: exit %d:\n%s", r.Code, r.Out())
		}
		for _, c := range setRefusals() {
			if err := os.WriteFile(file, []byte(setLine(string(was), c.key, c.line)), 0o600); err != nil {
				t.Fatal(err)
			}
			if r := run("fleet", "check"); r.Code == 0 || !strings.Contains(flat(r.Out()), c.words) {
				t.Errorf("check of %s: exit %d, want refused in the words a set gives, %q:\n%s", c.line, r.Code, c.words, r.Out())
			}
		}
	})
	t.Run("a dry run prints the change and writes nothing", func(t *testing.T) {
		t.Parallel()
		needsSet(t)
		file, was, run := setMachine(t)
		r := run("config", "set", "builder-2", "model", "vendor-b", "--dry-run")
		if out := r.Out(); !strings.Contains(out, `model = "vendor-a"`) || !strings.Contains(out, `model = "vendor-b"`) || !strings.Contains(out, "dry run, nothing written") {
			t.Errorf("the dry run: exit %d, want the line it would change and that nothing was written:\n%s", r.Code, out)
		}
		unchanged(t, file, was, "a dry run")
	})
	t.Run("--apply changes one line and keeps the comments", func(t *testing.T) {
		t.Parallel()
		needsSet(t)
		file, was, run := setMachine(t)
		if r := run("config", "set", "builder-2", "model", "vendor-b", "--apply"); r.Code != 0 {
			t.Fatalf("--apply: exit %d:\n%s", r.Code, r.Out())
		}
		now, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		before, after := strings.Split(string(was), "\n"), strings.Split(string(now), "\n")
		if len(after) != len(before) {
			t.Fatalf("--apply made %d lines of %d:\n%s", len(after), len(before), now)
		}
		for i := range before {
			want := before[i]
			if want == `model = "vendor-a"` {
				want = `model = "vendor-b"`
			}
			if after[i] != want {
				t.Errorf("line %d is %q, want %q:\n%s", i+1, after[i], want, now)
			}
		}
		if r := run("fleet", "check"); r.Code != 0 {
			t.Errorf("check after the set: exit %d:\n%s", r.Code, r.Out())
		}
	})
	t.Run("a value or a key the file does not take is refused in check's words", func(t *testing.T) {
		t.Parallel()
		needsSet(t)
		file, was, run := setMachine(t)
		for _, c := range setRefusals() {
			for _, apply := range []bool{false, true} {
				args := []string{"config", "set", "builder-2", c.key, c.value}
				if apply {
					args = append(args, "--apply")
				}
				if r := run(args...); r.Code == 0 || !strings.Contains(flat(r.Out()), c.words) {
					t.Errorf("%v: exit %d, want refused in check's words, %q:\n%s", args, r.Code, c.words, r.Out())
				}
				unchanged(t, file, was, strings.Join(args, " "))
			}
		}
	})
}
