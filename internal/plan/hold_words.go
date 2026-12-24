package plan

// What a hold is said as, by status, park and stop: a person's stop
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
	case h.For == NotAsked:
		return fmt.Sprintf("off: %s started another agent, and nobody asked for this one; %s starts it, or a note sent to it, and %s starts the whole fleet",
			names.Tool+" "+names.FromVerb(h.By), names.Expand(names.Tool+" {start} "+name), names.Expand(names.Tool+" {up}"))
	case h.Reason == Asleep:
		return AsleepNote
	case h.For == EngineStop:
		return ParkedNote + "; a stop of the Engine paused it, and " + names.Expand(names.Tool+" {up}") + " starts it with its fleet"
	case h.For == AskedBack:
		return ParkedNote + "; its fleet was started again, so it starts by itself once it can"
	case h.Reason == Parked && h.For != "":
		return ParkedNote + "; " + h.For
	case h.Reason == Parked:
		return ParkedNote
	}
	return StoppedWords(h, name)
}

// RoomFor is the agent a round parked h's agent to make room for, as the
// round's reason names it (room.go): "" where it was held for anything else.
func RoomFor(h Stop) string {
	why, made := strings.CutPrefix(h.For, "made room: ")
	why, _, waits := strings.Cut(why, " waits on ")
	if at := strings.LastIndex(why, " and "); made && waits && at >= 0 {
		return why[at+len(" and "):]
	}
	return ""
}

// StoppedWords is name held down by the person's stop h: nothing wakes it,
// a note included, until a start.
func StoppedWords(h Stop, name string) string {
	return fmt.Sprintf("%s: nothing wakes it, and its notes wait until %s",
		HeldBy(h), names.Expand(names.Tool+" {start} "+name+""))
}

// HeldBy is the person's stop h in words: who held the agent down and when,
// and where it was off already, what had put it off.
func HeldBy(h Stop) string {
	by := names.Tool + " " + names.FromVerb(h.By)
	since := h.At.UTC().Format("2 Jan 15:04Z")
	switch h.For {
	case WasAsleep:
		return fmt.Sprintf("held down by %s; it was already off, stood down idle at %s", by, since)
	case WasParked:
		return fmt.Sprintf("held down by %s; it was already off, paused at %s", by, since)
	case WasOff:
		return fmt.Sprintf("held down by %s at %s; it was already off", by, clock.HM(h.At))
	}
	who, fleet := strings.CutPrefix(h.For, StoodDownBy)
	if !fleet {
		return fmt.Sprintf("held down by %s at %s", by, clock.HM(h.At))
	}
	if who == "" {
		who = "a person"
	}
	what := "stood down"
	if strings.Contains(h.By, "--all") {
		what = "the fleet was stood down"
	}
	return fmt.Sprintf("%s by %s at %s (%s)", what, who, clock.HM(h.At), by)
}

// ParkedSaid is what park says of name once it closed it: next is the rule's
// answer for its next start, and stop the person's stop that still holds it,
// if one does.
func ParkedSaid(name, next string, stop Stop, stopped bool) string {
	start := names.Expand(names.Tool + " {start} " + name + "")
	switch {
	case stopped:
		return name + " is paused, and still " + StoppedWords(stop, name)
	case !strings.HasPrefix(next, "resume"):
		return fmt.Sprintf("%s is paused: %s, or a note sent to it, starts it again; %s", name, start, next)
	}
	return fmt.Sprintf("%s is paused: %s resumes it, or a note sent to it", name, start)
}

// PersonsStop is the person's stop that holds agent: false for none, for an
// asleep or parked hold, and for holds that can't be read.
func (h Holds) PersonsStop(agent string) (Stop, bool) {
	holds, err := h.ReadStopped()
	s, ok := holds[agent]
	return s, err == nil && ok && !Wakes(s.Reason)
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
		out += names.Expand(names.Tool + " {start} <name>")
	}
	if len(unread) > 0 {
		out += "; held notes unread for " + strings.Join(unread, "; ")
	}
	return out
}
