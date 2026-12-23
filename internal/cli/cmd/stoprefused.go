package cmd

// stop NAME's end where the stop check refused it (R3): what the check
// answered, line by line, that nothing was touched, and the two ways on.

import (
	"strings"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// notChecked opens why, in the worker's reason, where the work could not be
// checked: it stands inside r3Before and r3After, so a reader that does not
// know it still takes the refusal for R3's.
const notChecked = "its work couldn't be checked: "

// refusedReason is out, a close R3 refused, as the worker tells its caller.
func refusedReason(out stopOutcome) string {
	if out.Unchecked {
		return r3Before + notChecked + out.Why + r3After
	}
	return r3Before + out.Why + r3After
}

// refusedFrom is the refusal last tells of, and whether it is R3's.
func refusedFrom(last spec.EngineAction) (stopOutcome, bool) {
	why, before := strings.CutPrefix(last.Reason, r3Before)
	why, after := strings.CutSuffix(why, r3After)
	if !before || !after {
		return stopOutcome{}, false
	}
	why, unchecked := strings.CutPrefix(why, notChecked)
	return stopOutcome{Unsaved: true, Unchecked: unchecked, Why: why, Code: ending.Code(ending.Refused)}, true
}

// endUnsaved is stop NAME's end where out, R3's refusal, left name running.
func endUnsaved(name string, out stopOutcome) int {
	what := "unsaved work"
	if out.Unchecked {
		what = "its work couldn't be checked"
	}
	e := ui.Refused(name + " was not stopped: " + what).Because(reasons.CauseUnsavedWork)
	ui.Ended.Store(&e) // the run log's word: the lines below are the ending's
	con.Log("")
	sayUnder(name, con.Bad("not stopped:")+" "+unsavedWords(out)+". Nothing was touched.")
	con.Log("")
	con.Info("%s%s", con.Column("keep it all, close it", 23), con.Action(nextLine(names.Tool+" "+names.Park+" "+name)))
	con.Info("%s%s", con.Column("or let it finish", 23), con.Action(nextLine(names.Tool+" "+names.Send+" "+name+` "push and stand down"`)))
	return ending.Code(ending.Refused)
}

// unsavedWords is what the stop check answered, its lines joined, after why
// it is not known where the work could not be checked.
func unsavedWords(out stopOutcome) string {
	var says []string
	if out.Unchecked {
		says = append(says, "its work couldn't be checked")
	}
	for l := range strings.Lines(out.Why) {
		if l = strings.TrimSuffix(strings.TrimSpace(l), "."); l != "" {
			says = append(says, l)
		}
	}
	if len(says) == 0 {
		return "unsaved work"
	}
	return strings.Join(says, "; ")
}

// nextLine is line, one that acts, as whoever runs this types it: an agent's
// says --apply, since without it an agent's command is refused until v0.7.
func nextLine(line string) string {
	if agentEnv() != "" {
		return line + " --apply"
	}
	return line
}
