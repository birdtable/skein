package brief

import (
	"fmt"
	"strings"
)

// A Dropped is one part of the brief the cap took out, in whole or in part:
// which part, how many bytes of it, and why. A caller can then say
// what the runtime's cap removed, where the text alone could not.
type Dropped struct {
	// Part is PartSummary, PartFixed, PartEnd, PartCard, or an instruction file as
	// "<level> instructions: <path>".
	Part string
	// Bytes is how much of the part was taken out, in UTF-8 bytes.
	Bytes int
	// Reason is why, in words a person reads.
	Reason string
}

// The parts that are not an instruction file.
const (
	PartSummary = "summary"     // the role card's summary, past SummaryMax
	PartFixed   = "fixed lines" // the lines before the instructions
	PartEnd     = "end"         // the end of the instructions, past the cap
)

// A Brief is the text SessionStart passes, and what was dropped to keep it
// under its cap, in the order the cut took it.
type Brief struct {
	Text    string
	Dropped []Dropped
}

// Capped is the brief under limit characters, and what it dropped to stay
// there. Its text for Max is Render's, byte for byte.
func Capped(in Input, limit int) Brief {
	text, dropped := render(in, limit)
	return Brief{Text: text, Dropped: dropped}
}

// headBody is an instruction file's heading and text as the brief carries
// them: an unread one has a heading that says so and no text.
func headBody(in Instruction) (string, string) {
	if in.Err != "" {
		return fmt.Sprintf("\n--- %s instructions: %s, unread: %s\n", in.Level, in.Path, in.Err), ""
	}
	return fmt.Sprintf("\n--- %s instructions: %s\n", in.Level, in.Path), strings.TrimRight(in.Text, "\n") + "\n"
}

// part is an instruction file's name as a Dropped part.
func part(in Instruction) string { return in.Level + " instructions: " + in.Path }

// whole is an instruction file taken out whole, heading and text.
func whole(in Instruction, reason string) Dropped {
	head, body := headBody(in)
	return Dropped{Part: part(in), Bytes: len(head) + len(body), Reason: reason}
}
