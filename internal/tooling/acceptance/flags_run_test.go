package acceptance

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// exitCodes are the codes of skein's endings, the table's and no other. A
// row expecting any other is a row written wrong, not a command that fails.
func exitCodes() []int {
	var codes []int
	for _, k := range ending.Kinds() {
		if !slices.Contains(codes, k.Code) {
			codes = append(codes, k.Code)
		}
	}
	slices.Sort(codes)
	return codes
}

// problems is what is wrong with a row before it runs: an empty name, args
// or flags, a code the commands never exit with, a flag its args do not
// carry, or a dry run (no --apply) that names files it writes.
func (r flagRow) problems() []string {
	var out []string
	if r.name == "" {
		out = append(out, "the row has no name")
	}
	if len(r.args) == 0 {
		out = append(out, "the row has no args")
	}
	if len(r.flags) == 0 {
		out = append(out, "the row names no flags, so it holds none")
	}
	for _, f := range r.flags {
		if !slices.ContainsFunc(r.args, func(a string) bool { return a == f || strings.HasPrefix(a, f+"=") }) {
			out = append(out, fmt.Sprintf("flag %s is not in args %v", f, r.args))
		}
	}
	if !slices.Contains(exitCodes(), r.code) {
		out = append(out, fmt.Sprintf("code %d is not one skein exits with (%v)", r.code, exitCodes()))
	}
	if !slices.Contains(r.args, "--apply") && len(r.wrote) > 0 {
		out = append(out, fmt.Sprintf("a dry run names the files %v it writes; it writes none (R1)", r.wrote))
	}
	return out
}

// run lays the row's files out in dir, runs the binary there and returns what
// differs from the row, empty when the row holds. It fails t only for what the
// harness cannot do.
func (r flagRow) run(t *testing.T, dir string) []string {
	t.Helper()
	for p, body := range r.files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := r.env
	if r.engine {
		if env = maps.Clone(r.env); env == nil {
			env = map[string]string{}
		}
		enginetest.Start(t, dir, env)
	}
	before := tree(t, dir)
	run := clitest.RunStdin
	if r.alone {
		bin := filepath.Join(isolate.TempDir(t), "skein")
		if err := os.Link(clitest.Binary(t), bin); err != nil {
			t.Fatalf("a skein alone: %v", err)
		}
		run = func(t *testing.T, dir string, env map[string]string, stdin string, args ...string) clitest.Result {
			t.Helper()
			return clitest.RunAtStdin(t, bin, dir, env, stdin, args...)
		}
	}
	res := run(t, dir, env, r.stdin, r.args...)
	var out []string
	if res.Code != r.code {
		out = append(out, fmt.Sprintf("exit %d, want %d:\n%s", res.Code, r.code, res.Out()))
	}
	for _, w := range r.stdout {
		if !strings.Contains(res.Stdout, w) {
			out = append(out, fmt.Sprintf("stdout lacks %q:\n%s", w, res.Stdout))
		}
	}
	for _, w := range r.stderr {
		if !strings.Contains(res.Stderr, w) {
			out = append(out, fmt.Sprintf("stderr lacks %q:\n%s", w, res.Stderr))
		}
	}
	var wrote []string
	for p, sum := range tree(t, dir) {
		if before[p] != sum {
			wrote = append(wrote, p)
		}
	}
	want := slices.Clone(r.wrote)
	for i := range want {
		want[i] = filepath.FromSlash(want[i])
	}
	sort.Strings(wrote)
	sort.Strings(want)
	if !slices.Equal(wrote, want) {
		out = append(out, fmt.Sprintf("wrote %v, want %v", wrote, want))
	}
	return out
}

// tree maps each file under dir, by its path under it, to a hash of its bytes.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		m[rel] = fmt.Sprintf("%x", sha256.Sum256(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// runFlagRows runs each row as a subtest in parallel, in a folder and a home
// of its own, and fails naming the row and what differs.
func runFlagRows(t *testing.T, rows []flagRow) {
	t.Helper()
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.name] {
			t.Errorf("two rows are named %q", r.name)
		}
		seen[r.name] = true
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			if p := r.problems(); len(p) > 0 {
				t.Fatalf("row %q: %s", r.name, strings.Join(p, "; "))
			}
			if d := r.run(t, t.TempDir()); len(d) > 0 {
				t.Errorf("row %q: %s", r.name, strings.Join(d, "\n"))
			}
		})
	}
}

// Every row of the matrix holds through the one built binary.
//
// What it costs when this fails: a flag a command thinning moved no longer
// does what it did, and nothing else says so.
func TestTheFlagMatrixHolds(t *testing.T) {
	t.Parallel()
	runFlagRows(t, flagRows)
}

// The runner itself: a row written wrong reds before it runs, naming itself,
// and a row that runs and differs reds naming what differs. Rows that hold
// run clean, a dry run writes nothing and an --apply row's wrote list is the
// files it left.
func TestTheFlagRunnerRedsWhatIsWrong(t *testing.T) {
	t.Parallel()
	bad := []struct {
		row  flagRow
		want string
	}{
		{flagRow{name: "no flags", args: []string{"version"}}, "names no flags"},
		{flagRow{args: []string{"version", "--json"}, flags: []string{"--json"}}, "no name"},
		{flagRow{name: "no args", flags: []string{"--json"}}, "no args"},
		{flagRow{name: "code 7", args: []string{"version", "--json"}, flags: []string{"--json"}, code: 7}, "code 7 is not one"},
		{flagRow{name: "code 75", args: []string{"version", "--json"}, flags: []string{"--json"}, code: 75}, "code 75 is not one"},
		{flagRow{name: "code 99", args: []string{"version", "--json"}, flags: []string{"--json"}, code: 99}, "code 99 is not one"},
		{flagRow{name: "flag not in args", args: []string{"version"}, flags: []string{"--json"}}, "flag --json is not in args"},
		{flagRow{name: "dry run names a file", args: []string{"fleet", "init", "--dry-run"}, flags: []string{"fleet", "init", "--dry-run"}, wrote: []string{"skein.toml"}}, "dry run names the files"},
	}
	for _, c := range bad {
		if p := strings.Join(c.row.problems(), "; "); !strings.Contains(p, c.want) {
			t.Errorf("row %q: problems %q, want %q", c.row.name, p, c.want)
		}
	}

	ok := flagRow{name: "version as JSON", args: []string{"version", "--json"}, flags: []string{"--json"}, stdout: []string{`"schema"`}}
	if p := ok.problems(); len(p) > 0 {
		t.Fatalf("a good row has problems: %v", p)
	}
	differ := []struct {
		name string
		row  flagRow
		want string
	}{
		{"a wrong code", flagRow{name: "wrong code", args: []string{"version", "--json"}, flags: []string{"--json"}, code: ending.Code(ending.Usage)}, "exit 0, want 2"},
		{"missing stdout words", flagRow{name: "words", args: []string{"version", "--json"}, flags: []string{"--json"}, stdout: []string{"no such words"}}, "stdout lacks"},
		{"missing stderr words", flagRow{name: "stderr", args: []string{"version", "--json"}, flags: []string{"--json"}, stderr: []string{"no such words"}}, "stderr lacks"},
		{"a dry run that writes", flagRow{name: "init with apply but no wrote", args: []string{"fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"}, flags: []string{"--apply"}}, "wrote ["},
	}
	for _, c := range differ {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := strings.Join(c.row.run(t, t.TempDir()), "\n")
			if !strings.Contains(d, c.want) {
				t.Errorf("differences %q, want %q", d, c.want)
			}
		})
	}

	runFlagRows(t, []flagRow{
		ok,
		{name: "a dry init writes nothing", args: []string{"fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--dry-run"}, flags: []string{"--project", "--repo"},
			files: map[string]string{"note.txt": "kept"}, stdout: []string{"dry run, nothing written"}},
	})
}
