package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// hint is the line a dry run ends on: the one that begins with skein and
// ends on --apply.
func hint(t *testing.T, r clitest.Result) []string {
	t.Helper()
	for _, l := range strings.Split(r.Out(), "\n") {
		if i := strings.Index(l, "skein "); i >= 0 && strings.HasSuffix(strings.TrimSpace(l), "--apply") {
			return strings.Fields(l[i:])
		}
	}
	t.Fatalf("no closing --apply line: exit %d\n%s", r.Code, r.Out())
	return nil
}

// Every dry run ends on the line that does what it showed, with every
// flag it was given, --file too, and that line, run as it is, does it.
//
// What it costs when this fails: `skein fleet init --fleet tidy --repo me/tidy`
// ends on `skein fleet init --apply`, and the person who copies it gets a project
// named after the folder.
func TestADryRunEndsOnTheLineThatAppliesIt(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	env["HOME"] = clitest.SignedIn(t, t.TempDir())
	elsewhere := t.TempDir()
	from := func(args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, elsewhere, env, args...)
	}
	again := func(r clitest.Result, want ...string) {
		t.Helper()
		line := hint(t, r)
		for _, w := range want {
			if !strings.Contains(" "+strings.Join(line, " ")+" ", " "+w+" ") {
				t.Errorf("the hint lacks %q: %s", w, strings.Join(line, " "))
			}
		}
		if r := from(line[1:]...); r.Code != 0 {
			t.Fatalf("%s: exit %d\n%s", strings.Join(line, " "), r.Code, r.Out())
		}
	}

	r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy")
	line := hint(t, r)
	if got := strings.Join(line, " "); got != "skein fleet init --fleet tidy --repo me/tidy --apply" {
		t.Errorf("init's hint: %s", got)
	}
	if r := run(line[1:]...); r.Code != 0 {
		t.Fatalf("init: exit %d\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	if b, _ := os.ReadFile(roster); !strings.Contains(string(b), `fleet    = "tidy"`) && !strings.Contains(string(b), `fleet = "tidy"`) || !strings.Contains(string(b), "me/tidy") {
		t.Fatalf("init's hint wrote another project:\n%s", b)
	}

	again(from("agent", "add", "web", "--kind", "builder", "--repo", "me/web", "--reports-to", "builder", "--file", roster),
		"--repo me/web", "--reports-to builder", "--file "+roster)
	if b, _ := os.ReadFile(roster); !strings.Contains(string(b), "me/web") || !strings.Contains(string(b), "reports_to") {
		t.Errorf("add's hint dropped its flags:\n%s", b)
	}

	for _, a := range []string{"builder", "web"} {
		pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", a))
	}
	again(from("fleet", "init", "--file", roster), "--file "+roster)

	again(from("agent", "start", "builder", "--fleet", "tidy"), "--project tidy")
	if !strings.Contains(calls(t, env), "new-session") {
		t.Errorf("start's hint started nothing:\n%s", calls(t, env))
	}
	if l := strings.Join(hint(t, from("fleet", "stop", "--file", roster)), " "); l != "skein fleet stop --file "+roster+" --apply" {
		t.Errorf("stop's hint: %s", l)
	}
	if l := strings.Join(hint(t, from("fleet", "start", "--file", roster)), " "); l != "skein fleet start --file "+roster+" --apply" {
		t.Errorf("up's hint: %s", l)
	}
}
