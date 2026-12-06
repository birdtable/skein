package claude

import (
	"strings"
	"testing"
)

// The 4 MiB bound and an empty or non-JSON payload: the reader refuses what
// it can't read and reads nothing from nothing, so a recording entry exits 0
// on each: a hook that can't read its payload never blocks the session.
func TestParseEventBounds(t *testing.T) {
	if MaxInput != 4<<20 {
		t.Fatalf("MaxInput is %d, want 4 MiB", MaxInput)
	}
	if e, err := ReadEvent(strings.NewReader("")); err != nil || e.Kind != "" || e.Background != -1 {
		t.Errorf("empty input: %+v, %v", e, err)
	}
	if _, err := ReadEvent(strings.NewReader("{not json")); err == nil {
		t.Error("a payload that is not JSON was read")
	}
	big := `{"prompt":"` + strings.Repeat("x", MaxInput) + `"}`
	if _, err := ReadEvent(strings.NewReader(big)); err == nil {
		t.Error("a payload over MaxInput was read")
	}
	if _, err := ParseEvent([]byte(big)); err == nil {
		t.Error("ParseEvent took a payload over MaxInput")
	}
}

// ParseEvent says what a payload says in skein's words and keeps it whole.
func TestParseEventReadsAPayload(t *testing.T) {
	raw := `{"session_id":"s1","hook_event_name":"PreToolUse","cwd":"/w","tool_name":"Bash","tool_input":{"command":"git push","file_path":"/a"},"background_tasks":[1,2]}`
	e, err := ParseEvent([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if e.Kind != "PreToolUse" || e.Session != "s1" || e.Cwd != "/w" || e.Tool != "Bash" || e.Command != "git push" || e.Target != "/a" || e.Background != 2 || string(e.Raw) != raw {
		t.Errorf("read wrong: %+v", e)
	}
	e, _ = ParseEvent([]byte(`{"tool_name":"SendMessage","tool_input":{"to":"hub","message":"x","notify_when_idle":true,"summary":"s"}}`))
	if s := e.Send; s.To != "hub" || s.Message != "x" || !s.NotifyWhenIdle || s.Summary != "s" {
		t.Errorf("send: %+v", s)
	}
	// Only skein's own focus and unfocus, by qualified name, are rewritten
	for payload, want := range map[string]string{
		`{"command_name":"skein:focus","command_args":"1h","prompt":"/focus 1h"}`: "/skein:focus 1h",
		`{"command_name":"skein:unfocus","command_args":""}`:                      "/skein:unfocus",
		`{"command_name":"focus","command_args":"1h","prompt":"/focus 1h"}`:       "/focus 1h",
		`{"command_name":"skein:other","prompt":"/skein:other"}`:                  "/skein:other",
		`{"prompt":"hello"}`: "hello",
	} {
		if e, _ := ParseEvent([]byte(payload)); e.Typed != want {
			t.Errorf("%s: typed %q, want %q", payload, e.Typed, want)
		}
	}
	if e, _ := ParseEvent([]byte(`{"background_tasks":"x"}`)); e.Background != -1 {
		t.Errorf("an unreadable list counted %d, want -1", e.Background)
	}
}

// ParseEvent never panics.
func FuzzParseEvent(f *testing.F) {
	f.Add([]byte(`{"tool_name":"Bash","tool_input":{"command":"git push"},"background_tasks":[1]}`))
	f.Fuzz(func(_ *testing.T, b []byte) {
		_, _ = ParseEvent(b)
	})
}
