package gate

import (
	"errors"
	"strings"
	"testing"
)

// A gated command in the text of a variable the line sets is held where Bash
// runs that text, and the variable is named. Text that Bash only hands on, as a
// commit message, is data and is not held.
//
// What it costs when this fails: a push the phase holds goes unjudged, or a
// commit whose message speaks of a push is refused.
func TestACommandInAVariablesTextIsHeldWhereItRuns(t *testing.T) {
	t.Parallel()
	rules := []string{"git push", "git push *", "make deploy *"}
	for line, name := range map[string]string{
		"x='git push'; $x":                                      "x",
		`x='git push'; eval "$x"`:                               "x",
		`x="git push" && ${x} origin main`:                      "x",
		"x=git; $x push origin main":                            "x",
		"x='push origin main'; git -C ../shop $x":               "x",
		"x=git; y=push; $x $y":                                  "x",
		"x=git; x+=' push'; $x":                                 "x",
		"x='git push'; y=$x; eval $y":                           "y",
		`x='cd shop; git push'; bash -c "$x"`:                   "x",
		"x='git push'; trap \"$x\" EXIT":                        "x",
		"x='git push'; bash <<< \"$x\"":                         "x",
		"x='git push' bash -c '$x'":                             "x",
		`bash -c 'x="git push"; $x'`:                            "x",
		"bash <<'E'\nx='git push'\n$x\nE":                       "x",
		`a=(git push origin main); "${a[@]}"`:                   "a",
		"for c in 'git status' 'git push'; do $c; done":         "c",
		"export x='git push'; env $x":                           "x",
		"x='git push'; skein job a -- $x":                       "x",
		"x='deploy prod'; make $x":                              "x",
		"x='git status'; x='git push'; $x":                      "x",
		"x='git push'; echo $($x)":                              "x",
		"x='git push'; f() { $x; }; f":                          "x",
		"x='git push " + strings.Repeat("a", 9000) + "'; $x -u": "x",
	} {
		if rule, got := Valued(rules, line); rule == "" || got != name {
			t.Errorf("%.80q: rule %q by $%s, want it held by $%s", line, rule, got, name)
		}
	}
	for _, line := range []string{
		`m='git push later'; git commit -m "$m"`,
		"m='git push later'; echo $m",
		"m='say git push'; echo \"$m\" > note.md",
		`m='see $(git push)'; git commit -m "$m"`,
		`a=('git push later'); git commit -m "${a[0]}"`,
		"x='git status'; $x",
		"x='git push'",
		"x='git push'; $y",
		"x=1; y=$((x + 1)); echo $y",
		"m='git push later'; n=1; echo $((n))",
		"for i in 1 2; do echo $i; done",
		"x='$x $x'; $x",
		"x='$y'; y='$x'; eval $x",
		"cat <<'E' > run.sh\nx='git push'\n$x\nE",
		`GO=go; "$GO" test ./internal/push/...`,
		"x='git push'; echo 'unterminated",
		"",
	} {
		if rule, name := Valued(rules, line); rule != "" {
			t.Errorf("%q: held by %q for $%s, want it let through", line, rule, name)
		}
	}
	if rule, _ := Valued(nil, "x='git push'; $x"); rule != "" {
		t.Errorf("held by %q where nothing is gated", rule)
	}
}

// Text Bash evaluates again, in arithmetic, a subscript or a prompt, can run a
// command from a variable. Such a line can't be read, so it is refused before
// any rule is asked, and no rule holds it here.
//
// What it costs when this fails: a push the phase holds goes unjudged, in a
// text that only Bash's arithmetic runs.
func TestACommandInTextBashEvaluatesAgainCannotBeRead(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		`x='a[$(git push)]'; echo $((x))`,
		"x='a[$(git push)]'; ((x))",
		"x='a[$(git push)]'; [[ x -eq 0 ]]",
		"x='a[$(git push)]'; declare -i y=x",
		"declare -i y; x='a[$(git push)]'; y=x",
		"x='a[$(git push)]'; let y=x",
		"x='a[$(git push)]'; y=x; echo $((y))",
		"x='a[$(git push)]'; echo ${b[x]}",
		"x='$(git push)'; echo ${x@P}",
	} {
		if _, err := Judged(line); !errors.Is(err, ErrUnparsed) {
			t.Errorf("%q: read, with %v, want it unread", line, err)
		}
	}
}

// Text the line runs from a variable and that can't be read is held as such,
// whatever words are in it; the same text as another word of a command is data.
//
// What it costs when this fails: a push written in a way the gate can't read
// goes out from a variable, where the same words on the line are refused.
func TestAVariablesUnreadTextIsHeldWhereItRuns(t *testing.T) {
	t.Parallel()
	for _, text := range []string{`git  push "a`, "{git,a}{b,c} push", "ls $(# a\ntrue)"} {
		for _, run := range []string{`eval "$x"`, `bash -c "$x"`, `trap "$x" EXIT`} {
			line := "x='" + text + "'; " + run
			if rule, name := Valued([]string{"git push *"}, line); rule != UnreadText || name != "x" {
				t.Errorf("%q: rule %q by $%s, want %q by $x", line, rule, name, UnreadText)
			}
		}
		if rule, _ := Valued([]string{"git push *"}, "x='"+text+`'; echo "$x"`); rule != "" {
			t.Errorf("%q, printed: held by %q", text, rule)
		}
		if rule, _ := Valued(nil, "x='"+text+`'; eval "$x"`); rule != "" {
			t.Errorf("%q: held by %q where nothing is gated", text, rule)
		}
	}
	for line, want := range map[string]string{
		`x='git push "a'; eval "$x"`:                             "git push *", // its rule, where the words are there
		`x='/w/a (b)/tool'; "$x" run`:                            "",           // Bash splits it and reads no more
		`x='/w/a (b)/tool'; "$x" ../run.sh`:                      "",
		`x='git  push origin (a'; $x`:                            "git push *",
		`b='/w/a (b)/bash'; x='{git,a}{b,c} push'; "$b" -c "$x"`: UnreadText,
	} {
		if rule, _ := Valued([]string{"git push *"}, line); rule != want {
			t.Errorf("%q: held by %q, want %q", line, rule, want)
		}
	}
}

// A line whose variables hold one another without end is read to a bound, and
// past it is held by the words it has, as a line that can't be read is.
//
// What it costs when this fails: one tool call holds the guard until its time
// is up, or a push behind enough variables goes unjudged.
func TestVariablesWithoutEndAreReadToABound(t *testing.T) {
	t.Parallel()
	grows := "x='$x a'; $x"
	if rule, _ := Valued([]string{"git push *"}, grows); rule != "" {
		t.Errorf("%q: held by %q, and says no push", grows, rule)
	}
	if rule, _ := Valued([]string{"git push *"}, grows+"; echo git push"); rule == "" {
		t.Error("past the bound a line that says push went through")
	}
}
