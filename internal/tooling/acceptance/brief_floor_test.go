package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// skein agent brief --size names an agent's start context by part, through the
// binary: skein's brief and skills and the config home's skills in tokens,
// the plugins unread where their list does not read, and Claude's tool
// definitions and system prompt unread, never 0; the total says the start
// context is more than it counts, and the keys that cut what is on are
// named. It writes nothing, and an agent the roster lacks is a usage error
// (#136).
//
// What it costs when this fails: a part skein can't read is shown as
// nothing, so the start context looks smaller than it is, or the floor
// changes what it reads.
func TestBriefFloor(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	home := env["CLAUDE_CONFIG_DIR"]
	for path, body := range map[string]string{
		filepath.Join(home, "skills", "review", "SKILL.md"): "---\nname: review\ndescription: Review a diff with care\n---\nbody\n",
		filepath.Join(home, "settings.json"):                `{"enabledPlugins": ["not a table"]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	roster := filepath.Join(dir, "skein.toml")
	src, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roster, append(src, "\n[brief]\nmax_chars = 2000\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skein.md"), []byte(strings.Repeat("Build the shop with care. ", 400)), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := []string{dir, env[clitest.VarConfig], env[clitest.VarState], env[clitest.VarData], home}
	// fleet init started an Engine, which writes its own files beside the brief
	engines := func(p string) bool {
		rel, err := filepath.Rel(env[clitest.VarState], p)
		return err == nil && engineWrites(rel)
	}
	before := snapshot(t, engines, roots...)
	if r := run("agent", "brief", "builder-1"); r.Code != 0 || !strings.Contains(r.Stdout, "you are") || strings.Contains(r.Stdout, "by part") {
		t.Errorf("agent brief is not the brief alone: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("agent", "brief", "builder-1", "--size")
	out := r.Stdout
	if r.Code != 0 {
		t.Fatalf("agent brief --size: exit %d:\n%s", r.Code, r.Out())
	}
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(`tidy/builder-1's start context, by part`),
		regexp.MustCompile(`part +before +after +cut by`),
		regexp.MustCompile(`skein's brief +[0-9]+ +[0-9]+ +\[brief\] max_chars\n`),
		regexp.MustCompile(`skein's skills +[0-9]+ +[0-9]+\n`),
		regexp.MustCompile(`skills in the config home +[0-9]+ +[0-9]+ +skills_enabled`),
		regexp.MustCompile(`plugins +unread +unread +plugins_enabled +the plugins Claude knows are unread`),
		regexp.MustCompile(`tool definitions +unread +unread +Claude's own, not published`),
		regexp.MustCompile(`system prompt +unread +unread`),
		regexp.MustCompile(`read: about [0-9]+ tokens before the roster's cuts, [0-9]+ after; [0-9]+ parts unread, so the start context is more than that`),
		regexp.MustCompile(`the roster could cut, .*skills_enabled \(1 of skills in the config home on\)`),
	} {
		if !want.MatchString(out) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "tool definitions                  0") {
		t.Errorf("the unread tool definitions read as 0:\n%s", out)
	}
	if m := regexp.MustCompile(`skein's brief +([0-9]+) +([0-9]+)`).FindStringSubmatch(out); m == nil || atoi(t, m[2]) >= atoi(t, m[1]) || atoi(t, m[2]) > 500 {
		t.Errorf("max_chars 2000 did not cut the brief below its whole size, to at most 500 tokens:\n%s", out)
	}
	for p, sum := range snapshot(t, engines, roots...) {
		if before[p] != sum {
			t.Errorf("agent brief wrote %s", p)
		}
	}
	if r := run("agent", "brief", "builder-1", "--file", filepath.Join(dir, "elsewhere", "skein.toml")); r.Code == 0 {
		t.Errorf("--file naming no roster read the one beside it: exit 0:\n%s", r.Out())
	}
	if r := run("agent", "brief", "nobody"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("an agent the roster lacks: exit %d:\n%s", r.Code, r.Out())
	}
}

// atoi is s as a number, failing the test where it is none.
func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return n
}
