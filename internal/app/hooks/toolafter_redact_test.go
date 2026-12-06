package hooks_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/redact"
)

// A Bash output holding an AWS access key comes back with the placeholder
// and the rule's id in place of the key; a clean output, and an output of a
// tool outside [rules.redact]'s list, return nothing, so the model reads
// what the tool gave it.
//
// What it costs when this fails: a secret a command printed reaches the
// model and the transcript, or a clean output is rewritten and the agent
// reads something its tool did not say.
func TestToolAfterRedacts(t *testing.T) {
	t.Parallel()
	set, err := redact.NewSet()
	if err != nil {
		t.Fatal(err)
	}
	key := "AKIA" + strings.Repeat("Q", 16)
	out := "aws_access_key_id = " + key + "\nregion = eu-west-1\n"
	tools := []string{"Bash", "Read"}

	r := hooks.ToolAfterRedact(set, tools, "Bash", out)
	if r.ToolOutput == nil {
		t.Fatal("a Bash output with an AWS key: no reply, want the rewritten output")
	}
	if strings.Contains(r.ToolOutput.Text, key) || !strings.Contains(r.ToolOutput.Text, "[redacted: aws-access-token]") {
		t.Errorf("the rewritten output %q: want the key gone and [redacted: aws-access-token] in its place", r.ToolOutput.Text)
	}
	if !strings.Contains(r.ToolOutput.Text, "region = eu-west-1") {
		t.Errorf("the rewritten output %q lost the text no rule fired on", r.ToolOutput.Text)
	}
	if r.ToolOutput.Tool != "Bash" || !slices.Equal(r.ToolOutput.Rules, []string{"aws-access-token"}) {
		t.Errorf("the reply names tool %q, rules %v; want Bash, [aws-access-token]", r.ToolOutput.Tool, r.ToolOutput.Rules)
	}

	if r := hooks.ToolAfterRedact(set, tools, "Bash", "ok\nregion = eu-west-1\n"); r.ToolOutput != nil {
		t.Errorf("a clean output: reply %+v, want none", r.ToolOutput)
	}
	if r := hooks.ToolAfterRedact(set, tools, "Glob", out); r.ToolOutput != nil {
		t.Errorf("a tool outside the list: reply %+v, want none", r.ToolOutput)
	}
}
