package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// initFlagRows are init's refusals and its dry run, each through the binary
// in an empty folder (hard rule 12, R1). A dry run writes nothing, init writes
// only a new skein.toml and leaves the one that is there as it was, and a name
// or a team the roster's check would refuse writes nothing and says why.
var initFlagRows = []flagRow{
	{name: "init --project --repo dry run writes nothing", args: []string{"init", "--project", "tidy", "--repo", "me/tidy"}, flags: []string{"--project", "--repo"},
		code: 0, stdout: []string{"would write      skein.toml", "dry run, nothing written"}},
	{name: "init --team 3 dry run says the team and writes nothing", args: []string{"init", "--project", "tidy", "--team", "3"}, flags: []string{"--project", "--team"},
		code: 0, stdout: []string{"3 agents (a lead, a builder and e2e)", "dry run, nothing written"}},
	{name: "init --apply refuses over a skein.toml", args: []string{"init", "--project", "tidy", "--apply"}, flags: []string{"--apply"},
		files: map[string]string{"skein.toml": "kept\n"}, code: 1, stdout: []string{"is there already, and init writes only a new one"}},
	{name: "init --project with capitals is refused by the check", args: []string{"init", "--project", "Tidy", "--apply"}, flags: []string{"--project"},
		code: ending.Code(ending.Usage), stderr: []string{`project "Tidy" is not a name: lower case letters, digits and -`}}, // what init's check refuses is the person's flags, a usage error
	{name: "init --team 99 is a usage error", args: []string{"init", "--team", "99", "--apply"}, flags: []string{"--team"},
		code: ending.Code(ending.Usage), stderr: []string{"--team 99: a team here is 1 to 6 agents"}},
}

// Each of init's refusals holds through the binary, in parallel.
//
// What it costs when this fails: init writes a roster the check refuses, or
// writes over the one a person has.
func TestInitsFlagsAreRefusedAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, initFlagRows)
}

// initApplied runs init --apply with args in a new folder called name and
// returns the skein.toml it wrote.
func initApplied(t *testing.T, name string, args ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if r := clitest.RunIn(t, dir, nil, append([]string{"init", "--apply"}, args...)...); r.Code != 0 {
		t.Fatalf("init %v: exit %d:\n%s", args, r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// --team 1, 3 and 4 write the roster the starter's goldens hold, byte for byte.
//
// What it costs when this fails: a team init writes drifts from the shape the
// docs and the check are held to, and nothing says so until a person reads it.
func TestInitsTeamWritesTheGoldenRoster(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 3, 4} {
		t.Run(fmt.Sprintf("team %d", n), func(t *testing.T) {
			t.Parallel()
			want, err := os.ReadFile(filepath.Join("..", "..", "cli", "cmd", "testdata", "golden", fmt.Sprintf("init-team-%d.toml", n)))
			if err != nil {
				t.Fatal(err)
			}
			got := initApplied(t, "tidy", "--project", "tidy", "--repo", "me/tidy", "--team", fmt.Sprint(n))
			if got != string(want) {
				t.Errorf("init --team %d wrote:\n%s\nwant the golden:\n%s", n, got, want)
			}
		})
	}
}

// Without flags the project is the folder's name, the repo is me/ and that
// name, and the pin is 0.1; --pin names another.
//
// What it costs when this fails: a project's skein.toml pins a version nobody
// chose, or names a repo from some other folder.
func TestInitsDefaultsAreTheFolderAndPinOnePointOne(t *testing.T) {
	t.Parallel()
	got := initApplied(t, "acme-site")
	for _, w := range []string{`project  = "acme-site"`, `skein    = "0.1"`, `repo = "me/acme-site"`} {
		if !strings.Contains(got, w) {
			t.Errorf("init with no flags lacks %q:\n%s", w, got)
		}
	}
	if p := initApplied(t, "acme-site", "--pin", "0.2"); !strings.Contains(p, `skein    = "0.2"`) {
		t.Errorf("init --pin 0.2 lacks the pin:\n%s", p)
	}
}
