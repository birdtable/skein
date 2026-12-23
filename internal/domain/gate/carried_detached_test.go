package gate

import "testing"

// A push that skein job --detach starts is a push: the gate reads the command
// after the --, whatever flags of skein job's own come before it.
//
// What it costs when this fails: --detach takes a push past the phase's gate.
func TestAPushInADetachedJobIsGated(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"skein job push --detach -- git push origin x",
		"skein job --detach push -- git push",
		"skein job push --detach --shell --again -- git -C ../o push origin x",
		"skein job push --detach -- sh -c 'git push origin x'",
	} {
		rule, words, err := Gated([]string{"git push", "git push *"}, line)
		if err != nil || rule == "" || len(words) < 2 || words[1] != "push" {
			t.Errorf("%q: rule %q words %q err %v, want the push gated", line, rule, words, err)
		}
	}
	if rule, _, _ := Gated([]string{"git push", "git push *"}, "skein job tests --detach -- go test ./x"); rule != "" {
		t.Errorf("a detached test run: gated by %q, want none", rule)
	}
}
