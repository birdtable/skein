package hook

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// What a session reads of a tool call refused with the Engine down is the
// page's frame, broken at the page's width.
//
// What it costs when this fails: an agent can't tell skein's refusal from its
// tool's own error, or isn't told who starts the Engine.
func TestTheEngineDownRefusalIsThePages(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	const pageWidth = 74
	x := newFixture(t, "builder-2", "building")
	x.d.Engine = &asked{err: spec.ErrEngineDown}
	x.run(EvPreToolUse, "", bash("ls"))
	var said struct {
		Hook struct {
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(x.out.Bytes(), &said); err != nil || said.Hook.Decision != deny {
		t.Fatalf("the hook answered %q (%v), want a deny", x.out.String(), err)
	}
	var got strings.Builder
	for l := range strings.Lines(said.Hook.Reason) {
		row := ""
		for w := range strings.FieldsSeq(l) {
			if row != "" && len(row)+1+len(w) > pageWidth {
				got.WriteString(row + "\n")
				row = ""
			}
			row = strings.TrimSpace(row + " " + w)
		}
		got.WriteString(row + "\n")
	}
	pageframe.Same(t, "3.6", got.String())
	uitest.Golden(t, "frame-3.6-80", got.String())
}
