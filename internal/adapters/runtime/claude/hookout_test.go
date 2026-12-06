package claude

import (
	"bytes"
	"os"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// bashGolden is PostToolUse's answer for a rewritten Bash output, as
// Claude's hooks document it: updatedToolOutput in Bash's own shape.
const bashGolden = "testdata/golden/posttooluse-bash.json"

// A Bash output a rule rewrote is answered with PostToolUse's
// updatedToolOutput in Bash's shape, its stdout the rewritten text; a
// reply with no rewrite, an empty one, or one for a tool with no shape
// here writes nothing, so the model reads the output as the tool gave it.
// SKEIN_GOLDEN=write rewrites the golden.
//
// What it costs when this fails: a secret a rule cleared reaches the model
// anyway, since Claude reads the original output when the shape is not the
// tool's, or a tool's output is replaced with nothing when no rule fired.
func TestToolOutputMapping(t *testing.T) {
	t.Parallel()
	var got bytes.Buffer
	r := guard.RewrittenOutput("Bash", "token=[redacted:acme-token]\n", []string{"acme-token"})
	if err := Encode(eventPostToolUse, r, &got); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(bashGolden, got.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(bashGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Errorf("a rewritten Bash output:\n got %s\nwant %s", got.String(), want)
	}
	for _, c := range []struct {
		name string
		r    spec.Reply
	}{
		{"no rule fired", guard.RewrittenOutput("Bash", "token=abc\n", nil)},
		{"no rewrite", spec.Reply{}},
		{"an empty rewrite", spec.Reply{ToolOutput: &spec.ToolOutput{Tool: "Bash", Rules: []string{"acme-token"}}}},
		{"a tool with no shape here", guard.RewrittenOutput("Write", "[redacted:acme-token]", []string{"acme-token"})},
	} {
		var none bytes.Buffer
		if err := Encode(eventPostToolUse, c.r, &none); err != nil || none.Len() != 0 {
			t.Errorf("%s wrote %q, %v; want nothing", c.name, none.String(), err)
		}
	}
}
