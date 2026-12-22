package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// The context the plan's resume rule asks for is read by the Engine's
// transcript reader, and one it can't read, or an Engine that does not
// answer, is unread, never 0 (R5). A context of 0 and an unread one both
// resume, so no plan's words hold this half.
//
// What it costs when this fails: a session whose size was not read is taken
// for an empty one.
func TestAContextThatCantBeReadIsUnreadNever0(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads and sets the environment
	const session = "11111111-2222-3333-4444-555555555555"
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	reads := engineReads{}
	swap(t, &EngineReads, func(string) spec.EngineReads { return reads })
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatalf("open: %d", code)
	}
	fl.World.Observed = map[string]plan.Observed{"builder": {Session: session}}
	cands, _ := candidates(t.Context(), fl.Dirs, fl.Roster)
	var dir string
	for _, c := range cands {
		if c.Agent == "builder" {
			dir = c.Dir
		}
	}
	tx := transcript.Path(p.claude, dir, session)
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	says := func(text string) {
		t.Helper()
		if err := os.WriteFile(tx, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	unread := func(what string) {
		t.Helper()
		if used, ok := fl.lastContext("builder"); ok {
			t.Errorf("%s: an unread context reads as %d", what, used)
		}
	}

	says(`{"sessionId":"` + session + `","type":"assistant","timestamp":"2026-06-01T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":200000,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n")
	if used, ok := fl.lastContext("builder"); !ok || used != 200000 {
		t.Fatalf("a transcript that reads: %d, %v, want 200000", used, ok)
	}
	reads.err = errors.New("no answer")
	unread("an Engine that does not answer")
	reads.err = nil
	says("{}\n")
	unread("a transcript with no reply")
	if err := os.Remove(tx); err != nil {
		t.Fatal(err)
	}
	unread("no transcript")
}
