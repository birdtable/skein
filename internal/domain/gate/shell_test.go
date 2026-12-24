package gate

import (
	"strconv"
	"strings"
	"testing"
)

var rules = []string{"git push *", "make deploy *"}

// A push is gated however it is spelled, and a push only mentioned, in a
// quoted argument, a comment or a heredoc's body, is not (a
// guard that grepped the whole text refused a ticket comment that said
// "git push").
//
// What it costs when this fails: either a paused phase's push goes out
// through `cd x && git push`, or every ticket comment about a push is
// refused and an agent stops for the night on it.
func TestAPushIsGatedAndAMentionIsNot(t *testing.T) {
	gated := []string{
		"git push origin ticket-7",
		"git push",
		"cd ../shop && git push -u origin HEAD",
		"npm test; git push",
		"FOO=1 git -C ../shop push",
		"env -i git push --force",
		"sudo -E make deploy prod",
		`bash -c "git push origin main"`,
		`sh -lc 'cd x; git push'`,
		"echo $(git push)",
		"echo `git push`",
		`echo "$(git push)"`,
		"eval git push",
		"/usr/bin/git push",
		"git push 2>&1 | tee log",
		"true &&\n  git push",
		"git push 'unterminated",
	}
	for _, c := range gated {
		if rule, _, _ := Gated(rules, c); rule == "" {
			t.Errorf("%q went through", c)
		}
	}
	allowed := []string{
		`gh issue comment 7 --body "pushed with git push at 3f2a9c1"`,
		`gh issue comment 7 --body 'make deploy prod is next'`,
		"ls # then git push",
		"git commit -m 'git push later'",
		"cat <<EOF > note.md\ngit push origin main\nEOF\nls",
		"cat <<-'END'\n\tmake deploy prod\n\tEND",
		"git status",
		"git pushx",
		"echo git push",
		"grep -r 'git push' docs",
		"printf '%s' \"\\\"git push\\\"\"",
	}
	for _, c := range allowed {
		rule, cmd, err := Gated(rules, c)
		if rule != "" || err != nil {
			t.Errorf("%q was gated by %q as %q (%v)", c, rule, cmd, err)
		}
	}
}

// What the matcher reads from a line: each simple command, with its
// quotes, assignments and wrappers taken off.
func TestCommandsAreReadAsAShellReadsThem(t *testing.T) {
	got, err := Commands(`A=1 nohup git -c x=y push "origin" 'main' && echo "a b" | wc -l`)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"git", "push", "origin", "main"}, {"echo", "a b"}, {"wc", "-l"}}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("%d: %q", i, got[i])
		}
	}
	deep := "git push"
	for range MaxDepth + 1 {
		deep = "sh -c " + strconv.Quote(deep)
	}
	for _, bad := range []string{`echo "open`, "echo $(open", "echo `open", deep} {
		if _, err := Commands(bad); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
	if _, err := Commands(strings.Repeat("a", MaxCommand+1)); err == nil {
		t.Error("a line past MaxCommand was read")
	}
	if rule, _, err := Gated(rules, `echo "open`); rule != "" || err == nil {
		t.Errorf("an unparsed line with no gated words was gated by %q", rule)
	}
}

// Patterns match word by word, with * for any words or none and globs in
// a word.
func TestPatterns(t *testing.T) {
	for _, c := range []struct {
		p    string
		w    string
		want bool
	}{
		{"git push *", "git push", true},
		{"git push *", "git pull", false},
		{"make deploy*", "make deploy-prod", true},
		{"npm run * --prod", "npm run build --prod", true},
		{"npm run * --prod", "npm run build", false},
		{"x [", "x [", false},
	} {
		if got := Match(c.p, strings.Fields(c.w)); got != c.want {
			t.Errorf("%q on %q: %v", c.p, c.w, got)
		}
	}
}

// The reader never panics or loops on any line.
func FuzzCommands(f *testing.F) {
	for _, s := range []string{"git push", `a "b" 'c' $(d) ` + "`e`", "cat <<EOF\nx\nEOF", "a\\", "sh -c"} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = Commands(s)
		_, _, _ = Gated(rules, s)
		_, _ = Valued(rules, s)
		_, _ = Valued(rules, "x='"+s+"'; $x; echo $((x))")
	})
}

// A git push inside { }, if, !, a
// function or a loop was read by the hand parser as a command named "{" or
// "then", and went through; an earlier fix held such a line by its words. The line is
// now read through, so the push inside is matched as a command, and a
// compound with no push in it, and every line allowed before, stay allowed.
//
// What it costs when this fails: the push gate is one { } away from open.
func TestAPushInsideACompoundIsHeldAndOtherCompoundsAreNot(t *testing.T) {
	rules := []string{"git push *"}
	for _, c := range []string{
		"{ git push origin main; }",
		"{ git push origin x; }",
		"if git push origin main; then :; fi",
		"if true; then git push; fi",
		"! git push origin main",
		"f() { git push; }; f",
		"f(){ git push; }; f",
		"function f { git push; }; f",
		"for i in 1 2; do git push; done",
		"while true; do git push; break; done",
		"until false; do git push; break; done",
		"case x in x) git push;; esac",
		"true && { git push; }",
		"sh -c 'git push'",
		"dash -c 'git push'",
		"ksh -c 'git push'",
		"sudo -u root git push",
		"trap 'git push' EXIT",
	} {
		rule, cmd, err := Gated(rules, c)
		if rule == "" {
			t.Errorf("%q went through", c)
		} else if err != nil || len(cmd) == 0 || cmd[0] != "git" {
			t.Errorf("%q was held by its words, not read: %q (%v)", c, cmd, err)
		}
	}
	for _, c := range []string{
		"{ echo hi; }",
		"if true; then echo ok; fi",
		"! false",
		"f() { echo hi; }; f",
		"for i in 1 2; do echo $i; done",
		"while true; do break; done",
		"git status",
		"echo git push",
		`echo "git push"`,
		"cat <<EOF\ngit push\nEOF",
	} {
		if rule, _, err := Gated(rules, c); rule != "" || err != nil {
			t.Errorf("%q was gated by %q (%v)", c, rule, err)
		}
	}
	// a line that can't be read is still held by the words it has
	if rule, _, err := Gated(rules, "git push 'unterminated"); rule == "" || err == nil {
		t.Errorf("an unterminated push was %q (%v)", rule, err)
	}
	deep := "git push"
	for range MaxDepth + 1 {
		deep = "sh -c " + strconv.Quote(deep)
	}
	if rule, _, err := Gated(rules, deep); rule == "" || err == nil {
		t.Errorf("a push nested past MaxDepth was %q (%v)", rule, err)
	}
}
