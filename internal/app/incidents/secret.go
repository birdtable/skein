// Package incidents finds the harm no rule covered (D14): a candidate is
// evidence for a person, raised off the hook path, and holds no secret (R6).
package incidents

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/birdtable/skein/internal/kernel/redact"
)

// Kind is the event a candidate is written as.
const Kind = "incident.candidate"

// SecretLeak is the type of a candidate for a secret in a tool's result.
const SecretLeak = "secret_leak"

// A ToolResult is one tool's result as a transcript holds it: the tool use
// it answers and its text.
type ToolResult struct {
	ToolUseID string
	Text      string
}

// A Candidate is one incident a detector raised: its kind and type, the
// tool use it was found in, the redaction rule that matched, and the
// digest of what matched, never the matched text.
type Candidate struct {
	Kind      string `json:"kind"`
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Rule      string `json:"rule"`
	Digest    string `json:"digest"`
}

// Secrets is a secret_leak candidate for each stretch of a result's text
// that kernel/redact's rules take out, in the order of the results and of
// each text. It runs over what the index feeder has read, off the hook
// path (9.2).
func Secrets(results []ToolResult) []Candidate {
	var out []Candidate
	for _, r := range results {
		for _, h := range redact.Scan(r.Text) {
			sum := sha256.Sum256([]byte(r.Text[h.Offset : h.Offset+h.Len]))
			out = append(out, Candidate{Kind: Kind, Type: SecretLeak, ToolUseID: r.ToolUseID, Rule: h.Rule,
				Digest: "sha256:" + hex.EncodeToString(sum[:])})
		}
	}
	return out
}
