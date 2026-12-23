package cmd

// A send as it is typed: one agent's name or several, then the text, which
// comes on stdin where none is given. Several are each sent to on their own,
// as so many sends: one that is refused does not hold the others.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// sendWords is the send o.Words asks for.
func sendWords(ctx context.Context, o SendOptions) int {
	d, code := readFolders(ctx)
	if code != 0 {
		return code
	}
	to, o, code := addressed(d, o) //nolint:contextcheck // the roster's read, as openFleetIn's
	if code != 0 {
		return code
	}
	if len(to) == 1 {
		o.Name = to[0]
		if !o.Held && o.Withdraw == "" { // the one the answer to --json is of
			ui.Agent.Store(o.Name)
		}
		return sendIn(ctx, o)
	}
	if o.Decides != "" {
		return ending.As(ending.Usage, ui.Die("--decides answers the question of one agent: name that agent alone"))
	}
	if !o.Held { // the one read of a file or of stdin, for every agent
		all := o
		all.Name = strings.Join(to, " ") // the line a refusal gives is for them all
		text, _, code := noteText(all)
		if code != 0 {
			return code
		}
		o.read = &text
	}
	return sendEach(ctx, o, to)
}

// addressed is the agents o.Words names, each once, and o with its text. The
// last word is the text, except where that word is an agent of the roster: the
// text then comes on stdin. Under a flag that leaves no text to type every
// word is a name, and a last one that is no agent is refused before anything
// is posted or delivered: it is a text typed beside the flag.
func addressed(d paths.Dirs, o SendOptions) (to []string, with SendOptions, code int) {
	to, o.Words = o.Words, nil
	last, named := to[len(to)-1], len(to) == 1
	if !named {
		if named, code = isAgent(d, o.File, last); code != 0 {
			return nil, o, code
		}
	}
	flag := ""
	switch {
	case o.Held:
		flag = "--held sends no text"
	case o.BodyFile != "":
		flag = "--body-file gives the note's text"
	case o.Withdraw != "":
		flag = "--withdraw sends no text"
	}
	switch {
	case flag != "" && !named:
		return nil, o, ending.As(ending.Usage, ui.Die("%s, so every word is an agent's name, and the roster declares no agent called %.40q: nothing was sent", flag, last))
	case flag != "":
	case !named:
		to, o.Text = to[:len(to)-1], last
	default:
		text, code := typedOnStdin(to)
		if code != 0 {
			return nil, o, code
		}
		o.BodyFile, o.read = "-", &text
	}
	var once []string
	for _, n := range to {
		if !slices.Contains(once, n) {
			once = append(once, n)
		}
	}
	return once, o, 0
}

// isAgent is whether word is an agent of the roster at file, which a word no
// name could be is not, with no roster read.
func isAgent(d paths.Dirs, file, word string) (is bool, code int) {
	if word == "" || strings.ContainsAny(word, " \t\r\n") || inbox.Long(word) {
		return false, 0
	}
	t, code := keptTree(d, file)
	if t == nil {
		return false, code
	}
	_, is = t.Formation.Agent(word)
	return is, 0
}

// typedOnStdin is the text of a send to the agents of to that was typed none:
// what stdin holds. A stdin with nothing in it is no text, as a terminal is,
// and code is the exit the refusal takes.
func typedOnStdin(to []string) (text string, code int) {
	if piped(os.Stdin) {
		var err error
		if text, err = pipedText(os.Stdin); err != nil {
			return "", ending.As(ending.Usage, ui.Die("%v", err))
		}
	}
	if text == "" {
		return "", ending.As(ending.Usage, ui.Die("the note has no text, %s being an agent's name: %s, or pipe the text in", to[len(to)-1],
			names.Expand(names.Tool+" {send} "+strings.Join(to, " ")+" \"<text>\"")))
	}
	return text, 0
}

// piped is whether f, the run's stdin, is a file or a pipe: a terminal, or no
// input at all, gives a send no text, and is not waited on for one.
func piped(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice == 0
}

// pipedWithin is how long a send given no text waits for the whole of it on
// stdin. Nobody asked for that wait, and an agent's shell may hand a command a
// pipe that never closes; --body-file - is asked for, and waits.
var pipedWithin = 10 * time.Second //nolint:gochecknoglobals // a seam the tests set, as deliveredWithin

// pipedText is the note's text from f, read to its end within pipedWithin. A
// read that is given up on ends with the process.
func pipedText(f *os.File) (string, error) {
	type read struct {
		text string
		err  error
	}
	got := make(chan read, 1)
	go func() {
		text, err := loop.NoteBody("-", f, os.Open, inbox.MaxBody)
		got <- read{text, err}
	}()
	select {
	case r := <-got:
		return r.text, r.err
	case <-time.After(pipedWithin):
		return "", fmt.Errorf("the note has no text: stdin was still open after %s, so nothing was sent. Give the text after the names, or --body-file - to wait for all of stdin", pipedWithin)
	}
}

// sendEach is o for each agent of to in turn, what each came to on a line of
// its own, and one ending. The exit is the first one's that got no note, which
// is the one to run again, else the first one's that was not woken for it.
func sendEach(ctx context.Context, o SendOptions, to []string) int {
	var short []string // the agents a second run is for
	first, fell := 0, ui.Ending{}
	for _, name := range to {
		o.Name = name
		e := ui.Failed("the error above says why")
		code := ending.Code(ending.Failed)
		if ctx.Err() == nil { // an interrupted run posts to nobody else
			code = ui.Rewording(func(said ui.Ending) ui.Ending { e = said; return ui.Ending{} }, func() int { return sendIn(ctx, o) })
		} else {
			e = ui.Failed("the run was interrupted before it")
		}
		con.Info("%s%s%s", con.Column(name, 20), con.Column(e.Paint(e.Word()), 11), e.What())
		told := slices.ContainsFunc(ui.Outcomes(), func(x ui.Outcome) bool { return x.Name == name })
		if listed := o.Held && con.DryRun(); !told && !listed {
			ui.AddOutcome(name, sentResult(code), e.Reason())
		}
		if code == 0 {
			continue
		}
		none := !strings.HasPrefix(e.What(), notePosted)
		if first == 0 || none && len(short) == 0 {
			first, fell = code, e
		}
		if none {
			short = append(short, name)
		}
	}
	summary := fmt.Sprintf("%d of %d agents, each on its line above", len(to)-len(short), len(to))
	switch {
	case con.DryRun() && first == 0:
		return dryRan("nothing sent: " + summary)
	case first == 0:
		return ui.End(ui.Done(summary))
	case len(short) == 0:
		ui.End(ui.NeedsYou("the note is posted to each, so don't send it again: "+summary, "").Because(fell.Reason()))
	default:
		ui.End(ui.NeedsYou(summary+"; run it again for "+strings.Join(short, " ")+" alone", "").Because(fell.Reason()))
	}
	return first
}

// sentResult is what a send of several came to for the one that exited code.
func sentResult(code int) string {
	switch {
	case code != 0:
		return ui.ResultRefused
	case con.DryRun():
		return ui.ResultPlanned
	}
	return ui.ResultSent
}
