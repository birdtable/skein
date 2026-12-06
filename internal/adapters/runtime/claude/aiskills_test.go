package claude

import (
	"encoding/json"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// claude_ai_skills false writes Claude's own switch, syncClaudeAiSkills
// false, into the session's settings; unset writes nothing and leaves
// Claude's own, and so does true, since Claude honours false only (G-528,
// #2656, R10).
//
// What it costs when this fails: every session loads the account's synced
// skills and pays their context though the roster turned them off, or a
// roster that never set the key turns them off for everyone.
func TestClaudeAISkills(t *testing.T) {
	t.Parallel()
	off, on := false, true
	for _, c := range []struct {
		name  string
		set   *bool
		wrote bool
	}{
		{"false writes the switch off", &off, true},
		{"unset writes nothing", nil, false},
		{"true writes nothing: Claude honours false only", &on, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			b, err := SettingsFile(spec.SettingsSpec{ClaudeAISkills: c.set})
			if err != nil {
				t.Fatal(err)
			}
			var out map[string]json.RawMessage
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatalf("%v: %s", err, b)
			}
			v, wrote := out["syncClaudeAiSkills"]
			if wrote != c.wrote || (wrote && string(v) != "false") {
				t.Errorf("syncClaudeAiSkills: written %v as %s, want written %v as false:\n%s", wrote, v, c.wrote, b)
			}
		})
	}
}
