package lifecycle

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/formation"
)

// WokenByRefusal is why from may not wake target, whose woken_by the roster
// src (shown as show) holds, and "" when it may (R2, #160). A person always
// may, and so does any sender where the list is unset or the roster does not
// read (R9: the check fails open). A note to a target that runs is a
// message, no wake: running says whether it does, and is asked only of a
// sender the list refuses, as it reads the launcher (FAULT #1902).
func WokenByRefusal(src []byte, show, from, target string, running func() bool) string {
	if from == formation.Operator {
		return ""
	}
	all, _, err := read.RosterWokenBy(show, src)
	by := all[target]
	if err != nil || by.Allows(from) || (running != nil && running()) {
		return ""
	}
	who := "only a person"
	if len(by.Names) > 0 {
		who = strings.Join(by.Names, ", ")
	}
	return fmt.Sprintf("%s may not wake %s: its woken_by (%s:%d) lets %s do it", from, target, by.At.File, by.At.Line, who)
}
