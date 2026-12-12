package claude

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func TestEncodeWritesEachEventsAnswerInClaudesJSON(t *testing.T) {
	for _, c := range []struct {
		name, event string
		r           spec.Reply
		want        string
	}{
		{"session start", "SessionStart", spec.Reply{Brief: "a <b> & c", Watch: []string{"/in"}},
			`{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"a <b> & c","watchPaths":["/in"]}}`},
		{"session start, watch only", "SessionStart", spec.Reply{Watch: []string{"/in"}},
			`{"hookSpecificOutput":{"hookEventName":"SessionStart","watchPaths":["/in"]}}`},
		{"expansion", "UserPromptExpansion", spec.Reply{Context: "focus set"},
			`{"hookSpecificOutput":{"hookEventName":"UserPromptExpansion","additionalContext":"focus set"}}`},
		{"deny", "PreToolUse", spec.Reply{Deny: "no"},
			`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no"}}`},
		{"stop block", "Stop", spec.Reply{StopBlock: StandDownWords},
			`{"decision":"block","reason":"` + StandDownWords + `"}`},
		{"stop context", "Stop", spec.Reply{StopContext: "skein note: take #12"},
			`{"hookSpecificOutput":{"hookEventName":"Stop","additionalContext":"skein note: take #12"}}`},
		{"permission denied", "PermissionRequest", spec.Reply{Deny: "skein: Bash: git add -A: ask your lead"},
			`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"skein: Bash: git add -A: ask your lead"}}}`},
		{"permission left to its person", "PermissionRequest", spec.Reply{}, ""},
		{"nothing to say", "SessionStart", spec.Reply{}, ""},
		{"an event without JSON", "PostToolUse", spec.Reply{Deny: "no"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := Encode(c.event, c.r, &b); err != nil {
				t.Fatal(err)
			}
			want := c.want
			if want != "" {
				want += "\n"
			}
			if b.String() != want {
				t.Errorf("got %q, want %q", b.String(), want)
			}
		})
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }

func TestADenyThatCannotBeWrittenExitsTwo(t *testing.T) {
	var errw strings.Builder
	if code := EncodeDeny(spec.Reply{Deny: "no"}, failing{}, &errw); code != 2 || errw.String() != "no" {
		t.Errorf("exit %d, stderr %q; want 2 and the reason", code, errw.String())
	}
	var out bytes.Buffer
	if code := EncodeDeny(spec.Reply{Deny: "no"}, &out, &errw); code != 0 || out.Len() == 0 {
		t.Errorf("a deny that writes exits %d with %q", code, out.String())
	}
}
