package claude

import "testing"

// A PostToolUse payload's response gives Event.Output the text the model
// reads: a string as it is, a shell tool's stdout then its stderr, and
// nothing for a response with no text (G-529).
//
// What it costs when this fails: the redaction at the tool call scans
// nothing, or scans the response's JSON, and a secret a command printed
// reaches the model.
func TestParseEventReadsAToolsOutput(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, response, want string
	}{
		{"a string response", `"hello\nworld"`, "hello\nworld"},
		{"a shell tool's stdout", `{"stdout":"out","stderr":"","interrupted":false}`, "out"},
		{"stdout then stderr on a line of its own", `{"stdout":"out","stderr":"warn"}`, "out\nwarn"},
		{"stderr alone", `{"stdout":"","stderr":"warn"}`, "warn"},
		{"an object with no stdout", `{"content":"x"}`, ""},
		{"a stdout of another type", `{"stdout":3}`, ""},
		{"null", `null`, ""},
		{"an array", `["a"]`, ""},
	} {
		raw := `{"hook_event_name":"PostToolUse","session_id":"s1","tool_name":"Bash","tool_response":` + c.response + `}`
		e, err := ParseEvent([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if e.Output != c.want {
			t.Errorf("%s: Output %q, want %q", c.name, e.Output, c.want)
		}
	}
	e, err := ParseEvent([]byte(`{"hook_event_name":"PostToolUse","session_id":"s1","tool_name":"Bash"}`))
	if err != nil || e.Output != "" {
		t.Errorf("no response: Output %q, %v; want none", e.Output, err)
	}
}
