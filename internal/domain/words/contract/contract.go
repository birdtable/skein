package contract

import (
	"fmt"
	"strings"
)

// The words a finding says what is missing in: an access read as missing,
// and one that could not be read, which blocks as a missing one does (R5,
// R9). The tool's own words follow in brackets.
const (
	NoAccess = "no access"
	NotRead  = "access not read"
)

// A Finding is an access that is missing, or could not be read.
type Finding struct {
	Check, Of string
	// Missing is what is missing, with the tool's words that said so.
	Missing string
	// Where is where it is set, "" when the reading could not say.
	Where string
	// Fix is what mends it, in words: what skein does itself, or whose it is
	// when skein can't, never a step for a person to type. Every builder of a
	// Finding fills it.
	Fix string
	// Blocks are the agents it holds back, as the caller knows them.
	Blocks []string
}

// ID is the finding's name, what and of what, which its Line begins with:
// a plan's blocked start points to the finding by it (#2489).
func (f Finding) ID() string { return f.Check + ": " + f.Of }

// Line is the finding's one text: what, of what, what is missing, and
// where it is set.
func (f Finding) Line() string {
	line := fmt.Sprintf("%s: %s", f.ID(), f.Missing)
	if f.Where != "" {
		line += "; where it's set: " + f.Where
	}
	return line
}

// BlocksLine says whom the finding holds back: every agent of project
// when it is all of its total, else each by name.
func (f Finding) BlocksLine(project string, total int) string {
	switch n := len(f.Blocks); n {
	case 0:
		return ""
	case total:
		return fmt.Sprintf("blocks: every agent of %s (%d)", project, n)
	default:
		return fmt.Sprintf("blocks: %s (%d)", strings.Join(f.Blocks, ", "), n)
	}
}
