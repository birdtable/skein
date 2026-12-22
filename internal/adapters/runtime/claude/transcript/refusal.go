package transcript

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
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
	// protectedPath ends the words of the runtime's own refusal to remove a
	// system path, whose line has no permissionDecision.
	protectedPath = `This path is protected from removal."`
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
	Meta        bool   `json:"isMeta"`
	Decision    struct {
		Source  string `json:"source"`
		Code    string `json:"reasonCode"`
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
		if json.Unmarshal(bytes.TrimSpace(b), &l) != nil || l.IsSidechain {
			continue
		}
		if use != "" {
			if bl, ok := blockOf(l, lineAssistant, func(bl refusalBlock) bool { return bl.Type == "tool_use" && bl.ID == use }); ok {
				out.Tool = cut(bl.Name, maxID)
				return out, true, nil
			}
			continue
		}
		// A prompt after the newest result starts a turn of its own, which
		// ends on no call: an earlier refusal is not its.
		if prompted(l) {
			return spec.RefusedCall{}, false, nil
		}
		bl, ok := blockOf(l, lineUser, func(bl refusalBlock) bool { return bl.Type == "tool_result" })
		if !ok {
			continue
		}
		if out, ok = refusedResult(l, bl); !ok {
			return spec.RefusedCall{}, false, nil
		}
		use = bl.UseID
	}
}

// blockOf is the first block is takes on l, a line of the type from. A
// content that is a string has no blocks, so no call or result.
func blockOf(l refusalLine, from string, is func(refusalBlock) bool) (refusalBlock, bool) {
	var blocks []refusalBlock
	if l.Type != from || json.Unmarshal(l.Message.Content, &blocks) != nil {
		return refusalBlock{}, false
	}
	i := slices.IndexFunc(blocks, is)
	if i < 0 {
		return refusalBlock{}, false
	}
	return blocks[i], true
}

// refusedResult is the refusal the result bl on l says, its tool unset, false
// where it says none or its time does not read.
func refusedResult(l refusalLine, bl refusalBlock) (spec.RefusedCall, bool) {
	rule, refused := refusedBy(l, bl)
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if !refused || err != nil || bl.UseID == "" {
		return spec.RefusedCall{}, false
	}
	return spec.RefusedCall{Rule: redact.Shapes().String(rule), At: at.UTC()}, true
}

// prompted is whether l is a prompt: a user line the runtime did not add
// itself, whose content is text.
func prompted(l refusalLine) bool {
	if l.Type != lineUser || l.Meta {
		return false
	}
	var text string
	if json.Unmarshal(l.Message.Content, &text) == nil {
		return true
	}
	var blocks []refusalBlock
	return json.Unmarshal(l.Message.Content, &blocks) == nil && len(blocks) > 0 && blocks[0].Type == "text"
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
		return cut(cmp.Or(l.Decision.Breaker, l.Decision.Code), maxID), true
	case l.DenialKind == deniedByRule && l.Decision.Source == "" && bytes.HasSuffix(bl.Content, []byte(protectedPath)):
		return "protected path", true
	}
	return "", false
}
