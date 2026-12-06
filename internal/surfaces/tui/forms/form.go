// Package forms is the terminal app's two questions, a confirm and a short form,
// built on huh. Each cancels on Esc, takes ACCESSIBLE and the streams it was given,
// and calls nothing itself: it returns what the caller then runs (R1).
package forms

import (
	"errors"
	"io"

	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"
)

// Streams is the terminal a question is asked on, and whether it is asked as plain lines.
// A nil In or Out leaves huh's own.
type Streams struct {
	In         io.Reader
	Out        io.Writer
	Accessible bool
}

// keymap is huh's default with Esc, as well as ctrl+c, leaving the form.
func keymap() *huh.KeyMap {
	k := huh.NewDefaultKeyMap()
	k.Quit = key.NewBinding(key.WithKeys("ctrl+c", "esc"), key.WithHelp("esc", "cancel"))
	return k
}

// build is a form of one group, with the Esc keymap, on the streams.
func build(s Streams, fields ...huh.Field) *huh.Form {
	f := huh.NewForm(huh.NewGroup(fields...)).
		WithTheme(huh.ThemeFunc(huh.ThemeBase)).
		WithKeyMap(keymap()).
		WithShowHelp(false).
		WithAccessible(s.Accessible)
	if s.In != nil {
		f = f.WithInput(s.In)
	}
	if s.Out != nil {
		f = f.WithOutput(s.Out)
	}
	return f
}

// Field is one line of a Form: the name its answer is returned under and what it asks.
type Field struct {
	Key   string
	Title string
}

// Form is a short form of typed lines, a note to send or a phase to name. Esc
// cancels it, and Values then holds nothing.
type Form struct {
	form   *huh.Form
	fields []Field
	vals   []string
}

// NewForm is a form asking each field in turn.
func NewForm(s Streams, fields ...Field) *Form {
	fm := &Form{fields: fields, vals: make([]string, len(fields))}
	hf := make([]huh.Field, len(fields))
	for i, f := range fields {
		hf[i] = huh.NewInput().Title(f.Title).Value(&fm.vals[i])
	}
	fm.form = build(s, hf...)
	return fm
}

// Run asks the form on its streams, and reports whether it was answered, not cancelled.
func (f *Form) Run() (bool, error) {
	err := f.form.Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return false, nil
	}
	return err == nil, err
}

// Cancelled is whether the form ended on Esc.
func (f *Form) Cancelled() bool { return f.form.State == huh.StateAborted }

// Values is each field's answer by its key, and nil unless the form was answered.
func (f *Form) Values() map[string]string {
	if f.form.State != huh.StateCompleted {
		return nil
	}
	out := make(map[string]string, len(f.fields))
	for i, fl := range f.fields {
		out[fl.Key] = f.vals[i]
	}
	return out
}
