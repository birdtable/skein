package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// engineMessages is a skein-engine's delivery of the test's own: it posts
// each message it takes into the inbox under d, as the Host does, and keeps
// it, or answers err when set.
type engineMessages struct {
	d    paths.Dirs
	took []spec.HostMessage
	err  error
}

func (e *engineMessages) Send(_ context.Context, m spec.HostMessage) (spec.HostMessage, error) {
	if e.err != nil {
		return m, e.err
	}
	if err := inbox.Post(e.d, m.Project, m.To, inbox.Note{ID: m.ID, At: m.At, From: m.From, Text: m.Text, Ticket: m.Ticket}); err != nil { //nolint:contextcheck // the inbox takes no context, as the Host's port to it does not
		return m, err
	}
	e.took = append(e.took, m)
	m.Held = m.To + " is stopped: its next start delivers it"
	return m, nil
}

// send hands its note to skein-engine for a fleet on the Engine's list,
// whose Host posts it, with its id, sender, words and ticket; send posts
// it no second time then, and says where the note went. A fleet
// not on the list, a note held for the operator's focus, or an Engine that
// does not answer posts to the inbox as before, the last saying why in one
// line. A dry run says the Engine would take it.
//
// What it costs when this fails: a note to an agent of an Engine's fleet
// goes round the Engine, which keeps no row of it and never retries it, or
// a down Engine loses the note.
func TestSendHandsItsNoteToTheEngineForAFleetOnItsList(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineMessages and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.worktree(t, "builder")
	noGates(t)
	e := &engineMessages{d: envDirs(t)}
	swap(t, &EngineMessages, func(string) spec.EngineMessages { return e })
	send := func(what, text string) string {
		t.Helper()
		out, code := capture(t, func() int {
			return Send(SendOptions{File: p.file, Name: "builder", Text: text, Ticket: "me/acme#41"})
		})
		if code != 0 {
			t.Fatalf("%s: exit %d\n%s", what, code, out)
		}
		return out
	}
	// posted is how many times text was posted to builder's inbox, whoever
	// posted it and whether or not its start has delivered it since.
	posted := func(text string) int {
		t.Helper()
		path, err := inbox.Path(envDirs(t), "acme", "builder")
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), text)
	}

	dryRun(t, false)
	send("a fleet not on the list", "review PR 40")
	if len(e.took) != 0 || posted("review PR 40") != 1 {
		t.Fatalf("a fleet not on the list: the Engine took %+v, send posted %d", e.took, posted("review PR 40"))
	}

	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	if out := send("a dry run", "review PR 41"); !strings.Contains(out, "would hand to skein-engine, whose Host posts it to builder's inbox, from") || len(e.took) != 0 {
		t.Errorf("a dry run: took %+v\n%s", e.took, out)
	}
	dryRun(t, false)
	out := send("a fleet on the list", "review PR 41")
	if len(e.took) != 1 || e.took[0].To != "builder" || e.took[0].Project != "acme" || e.took[0].Text != "review PR 41" ||
		!strings.HasPrefix(e.took[0].ID, "send-") || e.took[0].Ticket == "" || e.took[0].At.IsZero() {
		t.Errorf("the Engine took %+v", e.took)
	}
	if n := posted("review PR 41"); n != 1 {
		t.Errorf("the note was posted %d times, want the Engine's once", n)
	}
	if !strings.Contains(out, "skein-engine took the note and holds it: builder is stopped") {
		t.Errorf("send does not say the Engine took it:\n%s", out)
	}

	e.err = fmt.Errorf("skein-engine at /s/engine.sock: %w", spec.ErrEngineDown)
	out = send("an Engine that does not answer", "review PR 42")
	if n := posted("review PR 42"); n != 1 || len(e.took) != 1 {
		t.Errorf("a down Engine: send posted %d, the Engine took %+v", n, e.took)
	}
	if !strings.Contains(out, "skein-engine did not take the note, so send posts it to builder's inbox itself") {
		t.Errorf("a down Engine is not said:\n%s", out)
	}
}
