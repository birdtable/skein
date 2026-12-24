package gate

import (
	"slices"
	"testing"
)

// TestAPushInASkeinJobIsGated: skein job runs what follows its --, so a push there is a push.
// Commands stays as the jobs matcher needs it, the wrapper whole.
func TestAPushInASkeinJobIsGated(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"skein job push -- git push origin x",
		"/usr/local/bin/skein job push -- git push origin x",
		"skein.exe job push -- git push",
		"skein job push --shell -- git -C ../o push origin x",
		"skein job push -- sh -c 'git push origin x'",
		"skein job a -- skein job b -- git push",
		"FOO=1 timeout 60 skein job push -- env git push",
		"skein --fleet f job push -- git push",
		"skein --json -q job push -- git push",
		"skein --shell=true job push -- git push",
		`"acme\skein.cmd" --fleet f job push -- git push`,
		"/acme/tools/skein.cmd --json job push -- git push",
	} {
		rule, words, err := Gated([]string{"git push", "git push *"}, line)
		if err != nil || rule == "" || len(words) < 2 || words[1] != "push" {
			t.Errorf("%q: rule %q words %q err %v, want the push gated", line, rule, words, err)
		}
	}
	for _, line := range []string{"skein job tests -- go test ./x", "skein job push", `skein job x -- echo "git push"`, "skein agent send a -- git push"} {
		if rule, _, _ := Gated([]string{"git push", "git push *"}, line); rule != "" {
			t.Errorf("%q: gated by %q, want none", line, rule)
		}
	}
	cmds, err := Commands("skein job push -- git push")
	if err != nil || len(cmds) != 1 || !slices.Equal(cmds[0], []string{"skein", "job", "push", "--", "git", "push"}) {
		t.Errorf("Commands gave %q, %v; want the wrapper alone", cmds, err)
	}
}
