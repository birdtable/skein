package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// skein hook floor names an agent's start context by part, through the
// binary: skein's brief and skills and the config home's skills in tokens,
// the plugins unread where their list does not read, and Claude's tool
// definitions and system prompt unread, never 0; the total says the start
// context is more than it counts, and the keys that cut what is on are
// named. It writes nothing, and an agent the roster lacks is a usage error
// (#2649, #136).
//
// What it costs when this fails: a part skein can't read is shown as
// nothing, so the start context looks smaller than it is, or the floor
// changes what it reads.
func TestBriefFloor(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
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
	roots := []string{dir, env["XDG_CONFIG_HOME"], env["XDG_STATE_HOME"], env["XDG_DATA_HOME"], home}
	none := func(string) bool { return false }
	before := snapshot(t, none, roots...)
	r := run("hook", "floor", "builder")
	out := r.Stdout
	if r.Code != 0 {
		t.Fatalf("hook floor: exit %d:\n%s", r.Code, r.Out())
	}
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(`tidy/builder's start context, by part`),
		regexp.MustCompile(`skein's brief +[0-9]+\n`),
		regexp.MustCompile(`skein's skills +[0-9]+\n`),
		regexp.MustCompile(`skills in the config home +[0-9]+ +skills_enabled`),
		regexp.MustCompile(`plugins +unread +plugins_enabled +the plugins Claude knows are unread`),
		regexp.MustCompile(`tool definitions +unread +Claude's own, not published`),
		regexp.MustCompile(`system prompt +unread`),
		regexp.MustCompile(`parts unread, so the start context is more than that`),
		regexp.MustCompile(`the roster could cut, .*skills_enabled \(1 of skills in the config home on\)`),
	} {
		if !want.MatchString(out) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "tool definitions                  0") {
		t.Errorf("the unread tool definitions read as 0:\n%s", out)
	}
	for p, sum := range snapshot(t, none, roots...) {
		if before[p] != sum {
			t.Errorf("hook floor wrote %s", p)
		}
	}
	if r := run("hook", "floor", "nobody"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("an agent the roster lacks: exit %d:\n%s", r.Code, r.Out())
	}
}
