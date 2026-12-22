package transcript

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"time"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The runtime's words for a refused call on the line of its result, read on
// 2026-12-22 in its own transcripts.
const (
	deniedByClassifier = "automode-blocked"
	deniedByRule       = "permission-rule"
	// sourceConfig is a permissionDecision made by a rule in the settings,
	// as against a hook's.
	sourceConfig = "config"
)

// classified is the classifier's refusal naming its rule. The name is the
// one part of a result's text that is kept: the rest may repeat the command.
var classified = regexp.MustCompile(`auto mode classifier\. Reason: \[([^\]\\"]{1,80})\]`)

// LastRefusal reads the transcript at path from its end back, no further
// than MaxTail, for the newest main-thread call's result: the call where a
// permission rule or the classifier refused it, false for any other result.
func LastRefusal(path string) (spec.RefusedCall, bool, error) {
	f, err := os.Open(path) //nolint:gosec // a transcript, by the path the runtime's hook gave
	if err != nil {
		return spec.RefusedCall{}, false, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: a failed close loses nothing
	st, err := f.Stat()
	if err != nil {
		return spec.RefusedCall{}, false, err
	}
	return refusalFrom(f, st.Size(), TailChunk)
}

type refusalLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	DenialKind  string `json:"toolDenialKind"`
	Decision    struct {
		Source  string `json:"source"`
		Breaker string `json:"circuitBreaker"`
	} `json:"permissionDecision"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type refusalBlock struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	UseID   string          `json:"tool_use_id"`
	Content json.RawMessage `json:"content"`
}

// refusalFrom is LastRefusal over the size bytes of f. The result comes
// after its call, so the walk finds the result and then the call's tool.
func refusalFrom(f io.ReaderAt, size, chunk int64) (spec.RefusedCall, bool, error) {
	var out spec.RefusedCall
	use := ""
	r := newBack(f, size, chunk, MaxTail)
	for {
		b, ok, err := r.prev()
		if err != nil || !ok {
			return spec.RefusedCall{}, false, err
		}
		var l refusalLine
		var blocks []refusalBlock
		// a prompt's content is a string: no blocks, so no call or result
		if json.Unmarshal(bytes.TrimSpace(b), &l) != nil || l.IsSidechain || json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		for _, bl := range blocks {
			switch {
			case use == "" && l.Type == lineUser && bl.Type == "tool_result":
				rule, refused := refusedBy(l, bl)
				at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
				if !refused || err != nil || bl.UseID == "" {
					return spec.RefusedCall{}, false, nil //nolint:nilerr // a result with no time read is no refusal, not a failed read
				}
				use, out = bl.UseID, spec.RefusedCall{Rule: redact.Shapes().String(rule), At: at.UTC()}
			case use != "" && l.Type == lineAssistant && bl.Type == "tool_use" && bl.ID == use:
				out.Tool = cut(bl.Name, maxID)
				return out, true, nil
			}
		}
	}
}

// refusedBy is the rule that refused the result bl on l, "" where the
// runtime named none, and whether a rule or the classifier did.
func refusedBy(l refusalLine, bl refusalBlock) (string, bool) {
	switch {
	case l.DenialKind == deniedByClassifier:
		if m := classified.FindSubmatch(bl.Content); m != nil {
			return string(m[1]), true
		}
		return "", true
	case l.DenialKind == deniedByRule && l.Decision.Source == sourceConfig:
		return cut(l.Decision.Breaker, maxID), true
	}
	return "", false
}
