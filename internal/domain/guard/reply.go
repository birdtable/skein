package guard

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// RewrittenOutput is the reply that has the runtime give the model text
// in place of tool's output, naming the rules that fired. With no rule
// fired it is the zero Reply, and the output passes as the tool gave it.
func RewrittenOutput(tool, text string, rules []string) spec.Reply {
	if len(rules) == 0 {
		return spec.Reply{}
	}
	return spec.Reply{ToolOutput: &spec.ToolOutput{Tool: tool, Text: text, Rules: slices.Clone(rules)}}
}
