package brief

import (
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// The brief carries the agent's role card whole, after the fixed lines, so it
// starts knowing its card, not a pointer to it. Under a small cap the
// instructions and the fixed lines' end (the inbox lines) go first and the
// card stays; only a card past the cap on its own is cut, and Dropped says so.
//
// What it costs when this fails: an agent under a small cap starts with its
// machine's notes and not its own role, and works the wrong job until it
// reads the card.
func TestRoleCard(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/role-card.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	card := Instruction{Level: "agent", Path: "agents/builder-2.md", File: "/f/agents/builder-2.md", Text: text}
	in := Input{Agent: "builder-2", Kind: "builder", Team: "shop", Chain: []string{"hub", "operator"}, Lead: "hub",
		MayAsk: true, Card: card.Path, RoleCard: card,
		Instructions: []Instruction{
			{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: long(30)},
			card,
		}}

	t.Run("whole", func(t *testing.T) {
		t.Parallel()
		c := Capped(in, Max)
		if !strings.Contains(c.Text, "\n--- role card: agents/builder-2.md\n"+text) {
			t.Errorf("the card is not in the brief whole:\n%s", c.Text)
		}
		if n := strings.Count(c.Text, "One ticket, one small PR"); n != 1 {
			t.Errorf("the card is carried %d times, want once", n)
		}
		if i, j := strings.Index(c.Text, "--- role card"), strings.Index(c.Text, "--- machine instructions"); i < 0 || j < i {
			t.Errorf("the card comes after the instructions (card %d, machine %d)", i, j)
		}
		if len(c.Dropped) != 0 {
			t.Errorf("dropped %v under Max", c.Dropped)
		}
	})

	t.Run("cut order", func(t *testing.T) {
		t.Parallel()
		const limit = 900
		c := Capped(in, limit)
		if n := utf8.RuneCountInString(c.Text); n > limit {
			t.Errorf("%d characters past the cap of %d", n, limit)
		}
		if !strings.HasSuffix(c.Text, "\n--- role card: agents/builder-2.md\n"+text) {
			t.Errorf("under a cap of %d the card is not whole:\n%s", limit, c.Text)
		}
		if !strings.Contains(c.Text, "you are          builder-2") {
			t.Errorf("the fixed lines' head is gone:\n%s", c.Text)
		}
		if strings.Contains(c.Text, "the ref ListAgents shows") || strings.Contains(c.Text, "machine instructions") {
			t.Errorf("the inbox lines or the instructions stayed while the card was due to be kept:\n%s", c.Text)
		}
		var parts []string
		for _, d := range c.Dropped {
			parts = append(parts, d.Part)
		}
		if want := []string{PartFixed, "machine instructions: machine.md"}; !slices.Equal(parts, want) {
			t.Errorf("dropped %q, want %q: the card stays", parts, want)
		}
	})

	t.Run("card past the cap", func(t *testing.T) {
		t.Parallel()
		big := in
		big.RoleCard.Text = long(200)
		c := Capped(big, 500)
		if n := utf8.RuneCountInString(c.Text); n > 500 {
			t.Errorf("%d characters past the cap of 500", n)
		}
		if got := c.Dropped[len(c.Dropped)-1]; got.Part != PartCard || got.Bytes == 0 {
			t.Errorf("the last part dropped is %+v, want the card, cut last", got)
		}
	})

	t.Run("unread", func(t *testing.T) {
		t.Parallel()
		u := in
		u.RoleCard = Instruction{Level: "agent", Path: card.Path, Err: "could not be read"}
		if got := Render(u); !strings.Contains(got, "--- role card: agents/builder-2.md, unread: could not be read") {
			t.Errorf("an unread card is not said to be unread:\n%s", got)
		}
	})

	t.Run("no card", func(t *testing.T) {
		t.Parallel()
		none := in
		none.RoleCard = Instruction{}
		if got := Render(none); strings.Contains(got, "--- role card") {
			t.Errorf("a brief with no card read carries one:\n%s", got)
		}
	})
}
