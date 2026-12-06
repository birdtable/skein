package forms

import (
	"errors"

	"charm.land/huh/v2"
)

// Confirm asks whether to run one command line, and shows that line. It calls
// nothing: Line is what the caller runs, once Yes says it may (R1).
type Confirm struct {
	title string
	line  string
	yes   bool
	done  bool // a Run returned an answer, as a form in accessible mode does not say
	form  *huh.Form
}

// NewConfirm is a confirm of title that names line, the command line the caller runs
// on a yes: the line the CLI prints as its apply line, word for word. Enter says yes.
func NewConfirm(s Streams, title, line string) *Confirm {
	c := &Confirm{title: title, line: line, yes: true}
	f := huh.NewConfirm().Title(title).Description(line)
	if s.Accessible {
		// the plain prompt draws a title and no description, and the line must be on it
		f = huh.NewConfirm().Title(title + "\n" + line)
	}
	c.form = build(s, f.
		Affirmative("Yes").
		Negative("No").
		Value(&c.yes))
	return c
}

// Run asks the confirm on its streams, as plain lines where Accessible. A failed
// read is an error and not a yes.
func (c *Confirm) Run() error {
	err := c.form.Run()
	if errors.Is(err, huh.ErrUserAborted) {
		c.yes = false
		return nil
	}
	c.done = err == nil
	return err
}

// Yes is whether it was answered yes: false until answered, and after Esc.
func (c *Confirm) Yes() bool { return (c.done || c.form.State == huh.StateCompleted) && c.yes }

// Line is the command line to run: the one shown after a yes, and empty otherwise.
func (c *Confirm) Line() string {
	if !c.Yes() {
		return ""
	}
	return c.line
}
