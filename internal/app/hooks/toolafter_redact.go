package hooks

import (
	"slices"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ToolAfterRedact is the answer to a finished tool call whose output is
// output (G-529): when tool is one of tools, the tools [rules.redact]
// names, and a rule of set fires on the output, a reply that has the runtime
// give the model the output with each match replaced by [redacted: <id>],
// naming the rules that fired. A tool outside tools, and an output no rule
// fires on, give the zero Reply and the output passes as the tool gave it.
// The reply carries the ids and never the text a rule matched (R9: a guard
// that only records never carries the secret).
func ToolAfterRedact(set redact.Set, tools []string, tool, output string) spec.Reply {
	if !slices.Contains(tools, tool) {
		return spec.Reply{}
	}
	text, ids := set.Apply(output)
	return guard.RewrittenOutput(tool, text, ids)
}
