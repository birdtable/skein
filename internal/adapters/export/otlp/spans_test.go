package otlp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fixture is one made-up run: a model call with a tool use under it, a second call whose usage
// was not read, and a tool use that names no call.
func fixture() (Run, []APICall, []ToolCall) {
	r := Run{ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", Project: "acme", Agent: "builder-2", Machine: "box",
		WorkItem: new("#12"), StartedAt: 1_700_000_000_000, EndedAt: new(int64(1_700_000_060_000)), Outcome: new("merged")}
	calls := []APICall{
		{ID: "msg_2", SessionID: "s1", At: 1_700_000_020_000, Model: new("claude-sonnet-5-5")},
		{ID: "msg_1", SessionID: "s1", At: 1_700_000_010_000, Model: new("claude-sonnet-5-5"), RequestedModel: new("sonnet"),
			StopReason: new("tool_use"), DurationMS: new(int64(1500)), TokensIn: new(int64(1200)), TokensOut: new(int64(80)),
			ReasoningOut: new(int64(20)), CacheRead: new(int64(900)), CacheWrite: new(int64(0))},
	}
	tools := []ToolCall{
		{ID: "toolu_2", SessionID: "s1", At: 1_700_000_030_000, Tool: "mcp__fs__read", MCPServer: new("fs")},
		{ID: "toolu_1", APICallID: new("msg_1"), SessionID: "s1", At: 1_700_000_011_500, Tool: "Bash", OK: new(true), EndedAt: new(int64(1_700_000_012_000))},
	}
	return r, calls, tools
}

// TestSpansGolden holds the span tree and its attributes to testdata/golden/run-1.json, and the
// ids to a second build of the same rows. SKEIN_GOLDEN=write writes the file.
//
// What it costs when this fails: a backend sees the run's calls under new span ids, so a resend
// doubles them, or the tree is wrong and a tool use hangs under the wrong call.
func TestSpansGolden(t *testing.T) {
	t.Parallel()
	r, calls, tools := fixture()
	got, err := Spans(r, calls, tools)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := Spans(r, calls, tools)
	if !bytes.Equal(got, again) {
		t.Error("a second build of the same run gave other bytes: an id or an order is not from the rows")
	}
	rev, _ := Spans(r, []APICall{calls[1], calls[0]}, []ToolCall{tools[1], tools[0]})
	if !bytes.Equal(got, rev) {
		t.Error("the rows' order changed the spans")
	}
	golden := filepath.Join("testdata", "golden", "run-1.json")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(got, '\n'), want) {
		t.Errorf("the spans moved from %s: SKEIN_GOLDEN=write go test -run TestSpansGolden ./internal/adapters/export/otlp, and read the diff", golden)
	}
}

// TestSpansHangUnderTheirParents holds the tree: one root, a chat under it, a tool use under its
// call and one that names no call under the root.
func TestSpansHangUnderTheirParents(t *testing.T) {
	t.Parallel()
	r, calls, tools := fixture()
	body, _ := Spans(r, calls, tools)
	byName := map[string]span{}
	var all []span
	for _, s := range decode(t, body) {
		byName[s.Name] = s
		all = append(all, s)
	}
	root := byName["invoke_agent builder-2"]
	if root.ParentSpanID != "" || len(all) != 5 {
		t.Fatalf("root parent %q, %d spans, want none and 5", root.ParentSpanID, len(all))
	}
	if got, want := byName["execute_tool Bash"].ParentSpanID, SpanID(root.TraceID, "api:msg_1"); got != want {
		t.Errorf("Bash hangs under %s, want its call %s", got, want)
	}
	if got := byName["execute_tool mcp__fs__read"].ParentSpanID; got != root.SpanID {
		t.Errorf("a tool use with no call hangs under %s, want the root", got)
	}
}

// TestUnreadIsLeftOut holds R5: a token count that was not read is no attribute, never 0.
func TestUnreadIsLeftOut(t *testing.T) {
	t.Parallel()
	r, calls, tools := fixture()
	body, _ := Spans(r, calls, tools)
	for _, s := range decode(t, body) {
		if s.SpanID != SpanID(s.TraceID, "api:msg_2") {
			continue
		}
		for _, a := range s.Attrs {
			if a.Key == "gen_ai.usage.input_tokens" || a.Key == "gen_ai.usage.output_tokens" {
				t.Errorf("an unread call carries %s", a.Key)
			}
		}
		return
	}
	t.Fatal("msg_2's span is missing")
}

// TestAttributesAreMapped holds every attribute key the encoder writes, on every span and on the
// resource, to names.go's table.
//
// What it costs when this fails: a key a person typed wrong reaches a backend, which files its
// values under a name no query knows.
func TestAttributesAreMapped(t *testing.T) {
	t.Parallel()
	r, calls, tools := fixture()
	body, _ := Spans(r, calls, tools)
	for _, k := range allKeys(t, body) {
		if !Mapped(k) {
			t.Errorf("attribute %q is emitted and is not in names.go", k)
		}
	}
	if len(allKeys(t, body)) == 0 {
		t.Fatal("no attribute was read from the body")
	}
	if Mapped("gen_ai.tool.nane") {
		t.Error("the table maps a misspelt key")
	}
}

func decode(t *testing.T, body []byte) []span {
	t.Helper()
	var doc struct {
		ResourceSpans []struct {
			ScopeSpans []struct {
				Spans []span `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.ResourceSpans[0].ScopeSpans[0].Spans
}

func allKeys(t *testing.T, body []byte) []string {
	t.Helper()
	var keys []string
	for _, s := range decode(t, body) {
		for _, a := range s.Attrs {
			keys = append(keys, a.Key)
		}
	}
	var doc struct {
		ResourceSpans []struct {
			Resource struct {
				Attributes []attr `json:"attributes"`
			} `json:"resource"`
		} `json:"resourceSpans"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	for _, a := range doc.ResourceSpans[0].Resource.Attributes {
		keys = append(keys, a.Key)
	}
	return keys
}
