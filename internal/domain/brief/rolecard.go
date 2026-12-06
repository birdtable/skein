package brief

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// PartCard is the role card as a Dropped part, cut only when the card alone
// passes the cap.
const PartCard = "role card"

// A role card is the file the roster's card names, carried whole after the
// fixed lines (D25): an agent starts knowing its card, not a pointer to it.
// Under a small cap the instructions go first, then the fixed lines' end,
// and the card last, only when it alone passes the cap. Its text comes as a
// value: the caller reads the file, the brief reads none.

// cardSection is the card as the brief carries it: a heading with its path,
// and its text, or a heading that says it is unread.
func cardSection(c Instruction) string {
	if c.Err != "" {
		return fmt.Sprintf("\n--- role card: %s, unread: %s\n", c.Path, c.Err)
	}
	return fmt.Sprintf("\n--- role card: %s\n", c.Path) + strings.TrimRight(c.Text, "\n") + "\n"
}

// others are the instructions but the card, so a card the roster also
// passes as an instruction file is carried once.
func others(ins []Instruction, card string) []Instruction {
	var out []Instruction
	for _, x := range ins {
		if x.Path != card {
			out = append(out, x)
		}
	}
	return out
}

// carded is the brief with its role card under limit runes, and what the cut
// took, in the order it was taken: the fixed lines' end, the instructions,
// then the card.
func carded(in Input, fixed string, limit int, dropped []Dropped) (string, []Dropped) {
	card := cardSection(in.RoleCard)
	rest := others(in.Instructions, in.RoleCard.Path)
	n := utf8.RuneCountInString(card)
	room := limit - n
	if utf8.RuneCountInString(fixed) <= room {
		text, more := instructions(rest, room-utf8.RuneCountInString(fixed))
		return fixed + card + text, append(dropped, more...)
	}
	kept := cut(fixed, max(room, 0))
	dropped = append(dropped, Dropped{Part: PartFixed, Bytes: len(fixed) - len(kept),
		Reason: fmt.Sprintf("the fixed lines and the role card pass the cap of %d characters; the fixed lines' end is cut and the card stays", limit)})
	for _, x := range rest {
		dropped = append(dropped, whole(x, "no room: the role card stays whole"))
	}
	if room >= 0 {
		return kept + card, dropped
	}
	c := cut(card, limit)
	return c, append(dropped, Dropped{Part: PartCard, Bytes: len(card) - len(c),
		Reason: fmt.Sprintf("the role card alone passes the cap of %d characters; its end is cut", limit)})
}
