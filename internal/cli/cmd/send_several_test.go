package cmd

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldTexts is the text of each note held for agent, oldest first.
func heldTexts(t *testing.T, agent string) string {
	t.Helper()
	notes, _, err := inbox.Held(envDirs(t), "acme", agent)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range notes {
		out = append(out, n.Text)
	}
	return strings.Join(out, "|")
}

// stopped is landed with every named agent held down by a person's stop, so
// what is sent to it stays in its inbox and starts nothing.
func stopped(t *testing.T, agents ...string) *project {
	t.Helper()
	p := landed(t)
	for _, a := range agents {
		if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), []string{a}, "stop "+a, fleetNow()); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// stdin gives the run text on its stdin, or no input at all for "".
func stdin(t *testing.T, text string) {
	t.Helper()
	path := os.DevNull
	if text != "" {
		path = isolate.TempDir(t) + "/stdin"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	swap(t, &os.Stdin, f)
}

// send with several names posts to each, once, and a name the roster does not
// hold stops none of the others: the exit is that one's, and the last lines
// say which to send to again.
//
// What it costs when this fails: one misspelt name keeps a note from the rest
// of a team, or the sender sends it again and the others get it twice.
func TestASendToSeveralPostsToEachPastARefusedOne(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := stopped(t, "builder-1", "builder-2")
	was := ui.SwapOutcomes(nil)
	t.Cleanup(func() { ui.SwapOutcomes(was) })
	out, code := capture(t, func() int {
		return Send(SendOptions{File: p.file, Words: []string{"builder-1", "ghost", "builder-2", "builder-1", "the freeze is at noon"}})
	})
	if code != ending.Code(ending.Usage) {
		t.Errorf("exit %d, want the refused name's:\n%s", code, out)
	}
	says(t, "a send to several", strings.Join(strings.Fields(out), " "), "acme declares no agent called ghost", "2 of 3 agents", "run it again for ghost alone")
	for _, a := range []string{"builder-1", "builder-2"} {
		if got := heldTexts(t, a); got != "the freeze is at noon" {
			t.Errorf("%s holds %q, want the note once", a, got)
		}
	}
	// --json has no one agent to name here, so its agents are these
	named := func() (out []string) {
		for _, o := range ui.SwapOutcomes(nil) {
			out = append(out, o.Name+" "+o.Result)
		}
		return out
	}
	if got := strings.Join(named(), ", "); got != "builder-1 held, ghost refused, builder-2 held" {
		t.Errorf("--json's agents: %s", got)
	}
	capture(t, func() int {
		return Send(SendOptions{File: p.file, Words: []string{"builder-1", "builder-3"}, Held: true})
	})
	if got := strings.Join(named(), ", "); got != "builder-1 held, builder-3 sent" {
		t.Errorf("--held's --json agents: %s", got)
	}
}

// send with names alone reads its text from stdin, once for all of them; with
// nothing there it posts nothing and says how to give one. A one-word text
// that is no agent's name is still the text.
//
// What it costs when this fails: the last agent named is sent as the note's
// text, or a send with no text waits for ever on a terminal.
func TestASendWithNoTextReadsStdin(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run and the process's stdin
	p := stopped(t, "builder-1", "builder-2")
	send := func(words ...string) (string, int) {
		return capture(t, func() int { return Send(SendOptions{File: p.file, Words: words}) })
	}
	for _, in := range []string{"", "\n"} { // no input at all, and a pipe with nothing in it
		for _, words := range [][]string{{"builder-1"}, {"builder-1", "builder-2"}} {
			stdin(t, in)
			if out, code := send(words...); code != ending.Code(ending.Usage) || !strings.Contains(out, "the note has no text") {
				t.Errorf("send %v with %q on stdin: exit %d, want usage:\n%s", words, in, code, out)
			}
		}
	}
	send("builder-1", "rebase")
	stdin(t, "the freeze is at noon\n")
	send("builder-1", "builder-2")
	if one, two := heldTexts(t, "builder-1"), heldTexts(t, "builder-2"); one != "rebase|the freeze is at noon" || two != "the freeze is at noon" {
		t.Errorf("held: builder-1 %q, builder-2 %q", one, two)
	}
}

// Under --body-file and --held every word is a name: a text typed beside them,
// or a last name the roster does not hold, is refused with nothing posted and
// nobody woken.
//
// What it costs when this fails: the file is posted, or the held notes are
// delivered, to the agents before the stray word, and only then is it refused.
func TestASendRefusesATextBesideAFlagThatLeavesNone(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := landed(t)
	n := inbox.Note{ID: "send-0001", At: fleetNow().Add(-time.Minute), From: "hub", Text: "the held one"}
	if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder-2", n); err != nil {
		t.Fatal(err)
	}
	body := isolate.TempDir(t) + "/brief.md"
	if err := os.WriteFile(body, []byte("the brief"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"take the next", "ghost"} {
		for flag, o := range map[string]SendOptions{"--body-file": {BodyFile: body}, "--held": {Held: true}} {
			o.File, o.Words = p.file, []string{"builder-2", word}
			out, code := capture(t, func() int { return Send(o) })
			if code != ending.Code(ending.Usage) {
				t.Errorf("send builder-2 %q %s: exit %d, want usage", word, flag, code)
			}
			says(t, flag, strings.Join(strings.Fields(out), " "), flag, "no agent called \""+word+"\"", "nothing was sent")
			if got := heldTexts(t, "builder-2"); got != "the held one" || len(p.starts()) != 0 {
				t.Errorf("send builder-2 %q %s: held %q, starts %v, want the note left and nobody woken", word, flag, got, p.starts())
			}
		}
	}
}

// A note too long for one, sent to several, is refused with the line that
// sends it to them all; and a send tells the one agent it is of, which the
// answer to --json names, and none where it is of several.
//
// What it costs when this fails: the line to run instead names no agent, or a
// script reads that one agent was refused what was meant for two.
func TestASendOfSeveralNamesThemAllAndOfOneTellsIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run and ui.Agent, the package's own
	p := stopped(t, "builder-1", "builder-2")
	was := ui.Agent.Load()
	t.Cleanup(func() { ui.Agent.Store(was) })
	for _, c := range []struct {
		words []string
		of    string
		says  string
	}{
		{[]string{"builder-1", "builder-2", strings.Repeat("x", 1001)}, "", "agent send builder-1 builder-2 --body-file <file>"},
		{[]string{"builder-1", strings.Repeat("x", 1001)}, "builder-1", "agent send builder-1 --body-file <file>"},
		{[]string{"builder-1", "rebase"}, "builder-1", ""},
	} {
		ui.Agent.Store("")
		out, _ := capture(t, func() int { return Send(SendOptions{File: p.file, Words: c.words}) })
		if got := ui.Agent.Load(); got != c.of {
			t.Errorf("a send to %v tells it is of %q, want %q", c.words[:len(c.words)-1], got, c.of)
		}
		if !strings.Contains(strings.Join(strings.Fields(out), " "), c.says) {
			t.Errorf("a send to %v does not say %q:\n%s", c.words[:len(c.words)-1], c.says, out)
		}
	}
}

// A send with no text gives up on a stdin that stays open, posts nothing and
// says how to give the text.
//
// What it costs when this fails: an agent whose shell hands it an open pipe
// hangs on its own send until its tool call is killed.
func TestASendGivesUpOnAStdinThatStaysOpen(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run and the process's stdin
	p := stopped(t, "builder-1")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = w.Close(), r.Close() }) // the writer first, which ends the read
	swap(t, &os.Stdin, r)
	swap(t, &pipedWithin, 50*time.Millisecond)
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Words: []string{"builder-1"}}) })
	if code != ending.Code(ending.Usage) || !strings.Contains(strings.Join(strings.Fields(out), " "), "stdin was still open after 50ms") || heldTexts(t, "builder-1") != "" {
		t.Errorf("exit %d, want usage and nothing posted:\n%s", code, out)
	}
}

// A dry send --held of notes whose ticket has closed lists them and says they
// would be dropped, not that nothing is held.
//
// What it costs when this fails: one run says a note is held and that none is.
func TestADryHeldSaysAStaleNoteWouldBeDropped(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the package's own
	p := landed(t)
	n := inbox.Note{ID: "send-0001", At: fleetNow().Add(-10 * time.Minute), From: "hub", Text: "41 is yours", Ticket: "me/acme#41", Seen: "open|v1"}
	if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder-1", n); err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Words: []string{"builder-1"}, Held: true}) })
	says(t, "the list", strings.Join(strings.Fields(out), " "), "would drop the note send-0001", "1 note held for builder-1", "none would be delivered")
	if code != 0 || strings.Contains(out, nothingHeld) || heldTexts(t, "builder-1") != "41 is yours" {
		t.Errorf("exit %d, want 0 and the note left:\n%s", code, out)
	}
}

// A dry send --held lists every note held, oldest first, marks those the
// caller may take back, a lead's own and an agent's but no person's, says what keeps the agent down and how to start it, and ends 0
// with the notes as they were. The delivery itself leaves the stop standing.
//
// What it costs when this fails: a lead reads "nothing held" of an agent with
// another's notes waiting, or a look at the notes wakes an agent a person
// stopped.
func TestADryHeldListsEveryNoteAndMarksTheCallersOwn(t *testing.T) {
	p := stopped(t, "builder-1")
	for i, from := range []string{"hub", "builder-3", "operator"} {
		n := inbox.Note{ID: "send-000" + from, At: fleetNow().Add(time.Duration(i-5) * time.Minute), From: from, Text: "from " + from}
		if err := inbox.Post(t.Context(), envDirs(t), "acme", "builder-1", n); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SKEIN_AGENT", "hub")
	held := func() (string, int) {
		out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Words: []string{"builder-1"}, Held: true}) })
		return strings.Join(strings.Fields(out), " "), code
	}
	dryRun(t, true)
	out, code := held()
	says(t, "the list", out, "from hub, yours to --withdraw from hub", "from builder-3, yours to --withdraw from builder-3", "from operator from operator", "3 notes held for builder-1, 2 of which hub may withdraw", "held down by skein agent stop builder-1", "fleet start starts it again")
	if code != 0 || strings.Index(out, "send-000hub") > strings.Index(out, "send-000builder-3") {
		t.Errorf("the list: exit %d, want 0 with the oldest first:\n%s", code, out)
	}
	dryRun(t, false)
	if out, code := held(); code != ending.Code(ending.Refused) || !strings.Contains(out, "fleet start starts it again") {
		t.Errorf("the delivery to a stopped agent: exit %d, want refused:\n%s", code, out)
	}
	if got := heldTexts(t, "builder-1"); got != "from hub|from builder-3|from operator" || len(p.starts()) != 0 {
		t.Errorf("held after: %q, starts %v", got, p.starts())
	}
}
