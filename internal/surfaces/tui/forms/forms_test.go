package forms

import (
	"strings"
	"testing"

	"charm.land/huh/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/kernel/names"
)

const title = "Park builder-2?"

// applyLine is the line `skein agent pause builder-2` prints as its apply line.
func applyLine() string { return names.Expand(names.Tool + " {park} builder-2 --apply") }

// run drives c with keys at 80 columns and counts the calls the action behind it gets:
// the caller's action runs only once the confirm has returned yes.
func run(c *Confirm, keys ...string) (uitest.Result, int) {
	res := uitest.Run(uitest.FormScreen(c.form), 80, 12, keys...)
	calls := 0
	if c.Yes() {
		calls++
	}
	return res, calls
}

func TestConfirm(t *testing.T) {
	t.Parallel()
	t.Run("esc returns no and calls nothing", func(t *testing.T) {
		t.Parallel()
		c := NewConfirm(Streams{}, title, applyLine())
		_, calls := run(c, "esc")
		if c.Yes() || c.Line() != "" || calls != 0 || c.form.State != huh.StateAborted {
			t.Fatalf("esc: yes=%v line=%q calls=%d state=%v", c.Yes(), c.Line(), calls, c.form.State)
		}
	})
	t.Run("enter returns the line it showed", func(t *testing.T) {
		t.Parallel()
		c := NewConfirm(Streams{}, title, applyLine())
		res, calls := run(c, "enter")
		if !c.Yes() || c.Line() != applyLine() || calls != 1 {
			t.Fatalf("enter: yes=%v line=%q calls=%d\n%s", c.Yes(), c.Line(), calls, res.Frame)
		}
	})
	t.Run("no then enter is no", func(t *testing.T) {
		t.Parallel()
		c := NewConfirm(Streams{}, title, applyLine())
		if _, calls := run(c, "right", "enter"); c.Yes() || calls != 0 {
			t.Fatalf("a no was a yes: line=%q", c.Line())
		}
	})
	t.Run("nothing is called before it returns", func(t *testing.T) {
		t.Parallel()
		c := NewConfirm(Streams{}, title, applyLine())
		if _, calls := run(c); calls != 0 || c.Line() != "" {
			t.Fatalf("calls=%d line=%q before an answer", calls, c.Line())
		}
	})
	t.Run("accessible is a plain prompt", func(t *testing.T) {
		t.Parallel()
		var out strings.Builder
		c := NewConfirm(Streams{In: strings.NewReader("y\n"), Out: &out, Accessible: true}, title, applyLine())
		if err := c.Run(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), title) || !strings.Contains(out.String(), "[Y/n]") || c.Line() != applyLine() {
			t.Fatalf("accessible prompt %q, line %q", out.String(), c.Line())
		}
	})
	t.Run("accessible no calls nothing", func(t *testing.T) {
		t.Parallel()
		c := NewConfirm(Streams{In: strings.NewReader("n\n"), Out: &strings.Builder{}, Accessible: true}, title, applyLine())
		if err := c.Run(); err != nil || c.Yes() || c.Line() != "" {
			t.Fatalf("err=%v yes=%v", err, c.Yes())
		}
	})
}

func TestConfirmShowsCommand(t *testing.T) {
	t.Parallel()
	want := applyLine()
	c := NewConfirm(Streams{}, title, want)
	res, _ := run(c)
	if !strings.Contains(res.Frame, want) {
		t.Fatalf("the confirm does not name %q, the line the CLI prints:\n%s", want, res.Frame)
	}
	uitest.Golden(t, "confirm-80", res.Frame)
	var out strings.Builder
	p := NewConfirm(Streams{In: strings.NewReader("y\n"), Out: &out, Accessible: true}, title, want)
	if err := p.Run(); err != nil || !strings.Contains(out.String(), want) {
		t.Fatalf("the plain prompt does not name %q: %q (%v)", want, out.String(), err)
	}
}

func TestForm(t *testing.T) {
	t.Parallel()
	f := NewForm(Streams{}, Field{Key: "note", Title: "Note"})
	uitest.Run(uitest.FormScreen(f.form), 80, 8, "hi", "esc")
	if !f.Cancelled() || f.Values() != nil {
		t.Fatalf("esc: cancelled=%v values=%v", f.Cancelled(), f.Values())
	}
	f = NewForm(Streams{}, Field{Key: "note", Title: "Note"})
	uitest.Run(uitest.FormScreen(f.form), 80, 8, "hi", "enter")
	if got := f.Values()["note"]; got != "hi" {
		t.Fatalf("note = %q", got)
	}
}
