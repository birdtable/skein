package incidents

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// fixtureKey is the made-up secret testdata/transcript_secret.jsonl's
// first tool result holds: a password of no entropy, which no real key is.
const fixtureKey = "x7x7x7x7x7x7x7x7"

// results reads the tool results of a transcript fixture: each user line's
// tool_result blocks, their content a string or text blocks.
func results(t *testing.T, path string) []ToolResult {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []ToolResult
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var l struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		var blocks []struct {
			Type      string          `json:"type"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type == "tool_result" {
				out = append(out, ToolResult{ToolUseID: b.ToolUseID, Text: textOf(b.Content)})
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// #2039: a transcript whose tool result holds a made-up key yields one
// secret_leak candidate, with the tool use, the rule and a digest, and no
// byte of the key in the row or the event written from it.
//
// What it costs when this fails: a leaked secret goes unseen, or the
// incident that reports it copies the secret into the ledger (R6).
func TestSecretLeak(t *testing.T) {
	t.Parallel()
	rs := results(t, "testdata/transcript_secret.jsonl")
	if len(rs) != 2 || !strings.Contains(rs[0].Text, fixtureKey) {
		t.Fatalf("the fixture read as %d results; want 2, the first holding the key", len(rs))
	}
	got := Secrets(rs)
	if len(got) != 1 {
		t.Fatalf("Secrets = %+v, want one candidate", got)
	}
	c := got[0]
	if c.Kind != Kind || c.Type != SecretLeak || c.ToolUseID != "toolu_01acme" || c.Rule == "" ||
		!strings.HasPrefix(c.Digest, "sha256:") || len(c.Digest) != len("sha256:")+64 {
		t.Errorf("candidate = %+v, want a secret_leak on toolu_01acme with a rule and a sha256 digest", c)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{fixtureKey, fixtureKey[:8], fixtureKey[8:]} {
		if strings.Contains(string(b), part) {
			t.Errorf("the candidate written holds %q of the key: %s", part, b)
		}
	}
	if again := Secrets(rs); again[0] != c {
		t.Errorf("the same result twice gave %+v then %+v", c, again[0])
	}
	if none := Secrets(rs[1:]); len(none) != 0 {
		t.Errorf("a result with no secret gave %+v", none)
	}
}
