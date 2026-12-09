package claude

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Claude declares mid-turn messaging partial, with a reason that says what
// is not documented, and a shared MCP server off, with one that says what
// sharing needs; both come
// out as the notes plan and doctor print.
//
// What it costs when this fails: the brief assumes a mid-turn message fires
// the hook and keeps the sender's wrapper, and twenty agents with one MCP
// server run twenty copies unsaid.
func TestCapsGaps(t *testing.T) {
	t.Parallel()
	d := Declared()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if m := d[spec.CapMessaging]; m.State != spec.CapPartial || !strings.Contains(m.Reason, "is not documented") {
		t.Errorf("messaging is %s (%q), want partial, saying what is not documented", m.State, m.Reason)
	}
	var shared *Gap
	for _, g := range Gaps() {
		if g.What == "a shared MCP server" {
			shared = &g
		}
	}
	if shared == nil || shared.State != spec.CapOff || !strings.Contains(shared.Reason, "speak HTTP") {
		t.Errorf("shared MCP server gap is %+v, want off, saying what sharing needs", shared)
	}
	notes := strings.Join((&Claude{}).Notes(), "\n")
	for _, want := range []string{"messaging is partial: ", "is not documented", "a shared MCP server is off: ", "speak HTTP"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes %q do not say %q", notes, want)
		}
	}
}
