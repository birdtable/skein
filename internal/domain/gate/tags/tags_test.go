package tags

import (
	"errors"
	"strings"
	"testing"
)

// calls are what every tag is put to: the runtime's tool name and, for Bash, the line.
func calls() []struct{ tool, line string } {
	return []struct{ tool, line string }{
		{"Bash", "git push origin main"},
		{"Bash", "  git push"},
		{"Bash", "git pull"},
		{"Bash", "echo git push"},
		{"Bash", "make deploy-prod"},
		{"Bash", "make deplo"},
		{"mcp__mail__send", ""},
		{"mcp__mail__send_all", ""},
		{"mcp__mail__resend", ""},
		{"mcp__mailer__send", ""},
		{"send", ""},
		{"mcp__payments__refund", ""},
		{"mcp__payments__charge", ""},
		{"mcp__paymentsx__refund", ""},
		{"Write", ""},
		{"WriteFile", ""},
		{"NotebookEdit", ""},
	}
}

// Each form matches its own fixture calls and none other: a bash: tag only
// Bash's line from its start, an mcp: tag only the runtime's mcp__server__tool
// whole (mcp:payments/* every tool of payments), a tool: tag only a tool's
// whole name, and a trailing * a prefix (ruling 43).
//
// What it costs when this fails: mcp:mail/send holds a tool merely named
// send, or one whose name holds it, a tag gates a server it does not name,
// or git push* holds an echo of the words.
func TestEachFormMatchesItsLinesAndNoneOther(t *testing.T) {
	t.Parallel()
	cases := []struct {
		tag  string
		want []string // "tool line" of each call it holds
	}{
		{"bash:git push*", []string{"Bash git push origin main", "Bash   git push"}},
		{"bash:make deploy*", []string{"Bash make deploy-prod"}},
		{"bash:git pull", []string{"Bash git pull"}},
		{"mcp:mail/send", []string{"mcp__mail__send "}},
		{"mcp:payments/*", []string{"mcp__payments__refund ", "mcp__payments__charge "}},
		{"tool:Write", []string{"Write "}},
		{"tool:Notebook*", []string{"NotebookEdit "}},
	}
	for _, c := range cases {
		tag, err := Parse(c.tag)
		if err != nil {
			t.Fatalf("%q: %v", c.tag, err)
		}
		var got []string
		for _, call := range calls() {
			if tag.Match(call.tool, call.line) {
				got = append(got, call.tool+" "+call.line)
			}
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s holds %q, want %q", c.tag, got, c.want)
		}
	}
}

// A tag that parses to nothing is an error check can name: no prefix,
// nothing after it, a * inside, or an mcp: tag that is not server/tool.
// Every bad tag in a list is named, and the good ones still parse.
//
// What it costs when this fails: a roster's typo gates nothing while
// check passes it, so the irreversible call it meant goes through.
func TestATagThatParsesToNothingIsAnError(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "git push*", "Bash(git push *)", "bash:", "bash:  ", "tool:", "mcp:", "mcp:mail", "mcp:/send", "mcp:mail/", "mcp:a/b/c", "bash:git * push", "tool:*Edit"} {
		if tag, err := Parse(s); !errors.Is(err, ErrTag) {
			t.Errorf("%q parsed to %+v, %v", s, tag, err)
		}
	}
	list, err := ParseAll([]string{"bash:git push*", "mcp:mail", "tool:", "tool:Write"})
	if len(list) != 2 || err == nil || !strings.Contains(err.Error(), `"mcp:mail"`) || !strings.Contains(err.Error(), `"tool:"`) {
		t.Errorf("ParseAll: %d tags, %v", len(list), err)
	}
}

// Held names the first tag that holds a call, by its text as written,
// and holds nothing for an empty list: no tag is built in (ruling 43).
//
// What it costs when this fails: a roster with no tags gates a call, or
// the line that says what held a call names the wrong tag.
func TestHeldNamesTheFirstTag(t *testing.T) {
	t.Parallel()
	if _, ok := Held(nil, "Bash", "git push origin main"); ok {
		t.Error("an empty list held a push")
	}
	list, err := ParseAll([]string{"tool:Write", " mcp:payments/* ", "mcp:payments/refund"})
	if err != nil {
		t.Fatal(err)
	}
	if tag, ok := Held(list, "mcp__payments__refund", ""); !ok || tag.Text != "mcp:payments/*" || tag.Kind != MCP {
		t.Errorf("held by %+v, %v", tag, ok)
	}
	if _, ok := Held(list, "Bash", "rm -rf build"); ok {
		t.Error("an untagged line was held")
	}
}
