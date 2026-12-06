package plan

// What a hold is said as, by status, park and stop (#3601): a person's stop
// outranks every note, so each says that nothing wakes the agent it holds
// and that its notes wait for a start.

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HoldNote is what status says of name, down under h: asleep, parked and for
// whom, or held by a person's stop.
func HoldNote(h Stop, name string) string {
	switch {
	case h.Reason == Asleep:
		return AsleepNote
	case h.Reason == Parked && h.For != "":
		return ParkedNote + "; " + h.For
	case h.Reason == Parked:
		return ParkedNote
	}
	return StoppedWords(h, name)
}

// StoppedWords is name held down by the person's stop h: nothing wakes it,
// a note included, until a start.
func StoppedWords(h Stop, name string) string {
	return fmt.Sprintf("held down by %s at %s: nothing wakes it, and its notes wait until %s",
		names.Expand(names.Tool+" "+h.By), clock.HM(h.At), names.Expand(names.Tool+" {start} "+name+" --apply"))
}

// ParkedSaid is what park says of name once it closed it: next is the rule's
// answer for its next start, and stop the person's stop that still holds it,
// if one does.
func ParkedSaid(name, next string, stop Stop, stopped bool) string {
	start := names.Expand(names.Tool + " {start} " + name + " --apply")
	switch {
	case stopped:
		return name + " is parked, and still " + StoppedWords(stop, name)
	case !strings.HasPrefix(next, "resume"):
		return fmt.Sprintf("%s is parked: %s, or a note sent to it, starts it again; %s", name, start, next)
	}
	return fmt.Sprintf("%s is parked: %s resumes it, or a note sent to it", name, start)
}

// PersonsStop is the person's stop that holds agent at path: false for none,
// for an asleep or parked hold, and for a file that can't be read.
func PersonsStop(path, agent string) (Stop, bool) {
	holds, err := ReadStopped(path)
	h, ok := holds[agent]
	return h, err == nil && ok && !Wakes(h.Reason)
}

// NotesLeft is what a stop adds to its held line for agents: how many notes
// wait for them, and for whom, since nothing wakes an agent a stop holds; ""
// when none wait. An inbox that can't be read is said, never none (R5).
func NotesLeft(dirs paths.Dirs, project string, agents []string) string {
	in, err := spec.WiredInbox()
	if err != nil {
		return ""
	}
	var held, unread []string
	total := 0
	for _, a := range agents {
		n, err := in.Pending(dirs.State, project, a)
		switch {
		case err != nil:
			unread = append(unread, a+": "+err.Error())
		case n > 0:
			held = append(held, fmt.Sprintf("%s %d", a, n))
			total += n
		}
	}
	var out string
	switch {
	case total == 1:
		out = "; 1 note held: " + held[0] + "; nothing wakes an agent a stop holds, so it waits until "
	case total > 1:
		out = fmt.Sprintf("; %d notes held: %s; nothing wakes an agent a stop holds, so they wait until ", total, strings.Join(held, ", "))
	}
	if out != "" {
		out += names.Expand(names.Tool + " {start} <name> --apply")
	}
	if len(unread) > 0 {
		out += "; held notes unread for " + strings.Join(unread, "; ")
	}
	return out
}
