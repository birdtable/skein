package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #158: the pointer to a long note fits one note, however long its first
// line, and names the file and the whole note's length.
//
// What it costs when this fails: a brief with a long first line is cut by
// the inbox, and the path to the rest is the part cut off.
func TestAPointerFitsOneNote(t *testing.T) {
	path := "/box/state/skein/acme/agents/builder/notes/send-1a2b3c4d.md"
	for _, text := range []string{"short title\nthe rest", strings.Repeat("ü", 5000)} {
		p := inbox.Pointer(text, path)
		if utf8.RuneCountInString(p) > inbox.MaxText || len(p) > inbox.MaxText || !strings.HasSuffix(p, "is in "+path+": read it)") {
			t.Errorf("%d bytes: %s", len(p), p)
		}
	}
	if p := inbox.Pointer("short title\nthe rest", path); !strings.HasPrefix(p, "short title (the whole note, 20 characters,") {
		t.Errorf("%s", p)
	}
}

// From an agent of acme, skein agent send to shop's builder-a, as
// shop/builder-a or by its bare name, posts nothing and refuses, naming
// builder-a's lead in shop, the roster that says so, and the sender's own
// lead to ask: whether a note crosses into another project is the scope
// rule's (D19), not send's.
//
// What it costs when this fails: the sender reads "no agent called
// builder-a", or a note is posted into a project whose guards it did not
// pass, and the yield ask goes to the wrong lead.
func TestASendToAnotherProjectsAgentNamesItsLead(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	shop := filepath.Join(isolate.TempDir(t), "skein.toml") // past its links, as registry.Register holds it
	if err := os.WriteFile(shop, []byte("project = \"shop\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\n"+
		"lead-b = { kind = \"lead\", repo = \"me/shop\" }\nbuilder-a = { kind = \"builder\", reports_to = \"lead-b\", repo = \"me/shop\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(envDirs(t), "shop", shop, time.Now()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_AGENT", "builder")
	dryRun(t, false)
	for _, name := range []string{"shop/builder-a", "builder-a"} {
		out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: name, Text: "yield the slot"}) })
		if code != ending.Code(ending.Refused) || !strings.Contains(out, "whose lead is shop/lead-b ("+shop+")") || !strings.Contains(out, "skein agent send --fleet shop builder-a") || strings.Contains(out, "ask your own lead") {
			t.Errorf("send %s: exit %d\n%s", name, code, out)
		}
	}
	for _, agent := range []string{"builder-a", "builder"} {
		for _, project := range []string{"shop", "acme"} {
			if notes, _, err := inbox.Held(envDirs(t), project, agent); err != nil || len(notes) != 0 {
				t.Errorf("%s/%s was posted %+v %v", project, agent, notes, err)
			}
		}
	}
}

// A dry run of send with the Engine down plans: it says the note would be
// posted, ends 0 and writes nothing, where it ended 1 on "could not read the
// inbox".
//
// What it costs when this fails: a person who looks at a send before
// applying it, on a machine whose Engine is stopped, is told the command
// failed and never sees what it would do.
func TestASendDryRunWithTheEngineDownPlansAndEndsZero(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the inbox and deliveredWithin, the package's own
	p := newProject(t, keepsRoster)
	for _, a := range []string{"hub", "builder-1"} {
		p.worktree(t, a)
	}
	dryRun(t, true)
	swap(t, &deliveredWithin, 0)
	inbox.Use(inbox.Rows{Open: func(string, string) (spec.InboxRows, error) { return nil, spec.ErrEngineDown }, Machine: func() string { return "box" }})
	t.Cleanup(func() { inbox.Use(inbox.NewMemory()) })
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder-1", Text: "take the next"}) })
	says(t, "a dry send with the Engine down", out, "would post to builder-1's inbox")
	if code != 0 || strings.Contains(out, "could not read") {
		t.Errorf("a dry send with the Engine down: exit %d, want 0 with no read error:\n%s", code, out)
	}
}
