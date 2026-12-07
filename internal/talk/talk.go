// Package talk tells whether an agent is "with you": the
// operator typed /skein:focus in its session and the focus has not ended, so
// skein holds its parks, stand-downs and agents' notes until it does.
//
// Nothing else opens it. A turn is never guessed to be a person's: skein's
// start brief, a cross-session message and a background task's notification
// are turns too, and only the operator's own command counts. The command
// reaches the spool as the turn's head, because the prompt hook receives a
// typed slash command as typed, not as the skill's expanded text; the window
// is read from the latest such turn, so no model has to choose to run
// anything. It reads the hook's own record of the turns, and a record it
// cannot read holds.
package talk

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The commands the operator types, the plugin's focus and unfocus skills.
const (
	FocusCmd   = "/" + names.Tool + ":focus"
	UnfocusCmd = "/" + names.Tool + ":unfocus"
)

// MaxFocus is the longest a focus may be asked for. A longer one is refused
// with the reason, not cut to it: the operator who typed 24h meant a day, and
// a focus left on overnight holds the fleet's parks and notes for as long.
const MaxFocus = formation.MaxTalkWindow

// A State is whether an agent is with a person now.
type State struct {
	With   bool
	Since  time.Time // when the focus was typed, when With and read
	Until  time.Time // when the focus lapses if /skein:unfocus does not come first
	Unread string    // why the turns could not be read, when With for that reason
}

// Reason is the state in words, "" when the agent is not with a person.
func (s State) Reason() string {
	switch {
	case !s.With:
		return ""
	case s.Unread != "":
		return "with you: its turns are unread (" + s.Unread + ")"
	}
	return fmt.Sprintf("with you since %s until %s", s.Since.UTC().Format("15:04Z"), s.Until.UTC().Format("15:04Z"))
}

// A Command is a focus or an unfocus the operator typed.
type Command struct {
	Open   bool          // /skein:focus; false is /skein:unfocus
	Length time.Duration // the length typed, zero for the roster's default
	Err    string        // why the length is refused, "" for a command that stands
}

// Parse reads prompt, a turn's head, as a command, and false for any turn
// that is not one: the command is the whole line, so a message that only
// names it is not a command.
func Parse(prompt string) (Command, bool) {
	f := strings.Fields(prompt)
	if len(f) == 0 {
		return Command{}, false
	}
	switch f[0] {
	case UnfocusCmd:
		return Command{}, true
	case FocusCmd:
	default:
		return Command{}, false
	}
	c := Command{Open: true}
	switch {
	case len(f) == 1:
	case len(f) > 2:
		c.Err = fmt.Sprintf("%q is more than one length: write it as 1h30m", strings.Join(f[1:], " "))
	default:
		d, err := time.ParseDuration(f[1])
		switch {
		case err != nil:
			c.Err = fmt.Sprintf("%q is not a length like 30m or 1h", f[1])
		case d <= 0:
			c.Err = fmt.Sprintf("%q is not above zero", f[1])
		case d > MaxFocus:
			c.Err = fmt.Sprintf("%q is over the longest focus, %s", f[1], strings.TrimSuffix(MaxFocus.String(), "0m0s"))
		default:
			c.Length = d
		}
	}
	return c, true
}

// Ack is the one line the agent says back for c typed at now, def being the
// roster's default length (zero for no window at all). The hook prints it
// and the skill tells the agent to say it as it stands.
func (c Command) Ack(def time.Duration, now time.Time) string {
	switch {
	case !c.Open:
		return "Focus released"
	case c.Err != "":
		return "Focus not set: " + c.Err
	case def <= 0:
		return "Focus not set: [talk] window is never in this roster, so skein holds nothing for a focus"
	}
	n := c.Length
	if n == 0 {
		n = def
	}
	return "Focused on you until " + now.Add(n).UTC().Format("15:04Z")
}

// Of is agent's state at now from its events, def being the roster's
// default focus length: the latest focus or unfocus the operator typed in
// its session decides, and a focus is open until its length is up. A zero def
// means no window: never with a person.
func Of(events []spool.Event, agent string, now time.Time, def time.Duration) State {
	var at time.Time
	var c Command
	for _, e := range events {
		if e.Agent != agent || e.Kind != spool.TurnStart || e.Str("from") != "" || e.TS.After(now) {
			continue
		}
		cmd, ok := Parse(e.Str("head"))
		if !ok || cmd.Err != "" || e.TS.Before(at) {
			continue
		}
		at, c = e.TS, cmd
	}
	if at.IsZero() || !c.Open || def <= 0 {
		return State{}
	}
	n := c.Length
	if n == 0 {
		n = def
	}
	if !now.Before(at.Add(n)) {
		return State{}
	}
	return State{With: true, Since: at, Until: at.Add(n)}
}

// turns is project's events over the last MaxFocus, from the build's event
// source, the spool alone where none is wired. A source that reads rows by
// kind is asked for the turns' starts only, since the hook reads this.
func turns(d paths.Dirs, project string, now time.Time) (spool.Read, error) {
	from := now.Add(-MaxFocus)
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return spool.Between(d, project, from, now)
	}
	if k, ok := src.(interface {
		OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error)
	}); ok {
		return k.OfKind(project, spool.TurnStart, from, now)
	}
	return src.Between(project, from, now)
}

// Read is agent's state at now, from the spool under d's last MaxFocus: a focus
// older than that has lapsed whatever its length. A spool that cannot be
// read holds the agent, and says so.
func Read(d paths.Dirs, project, agent string, now time.Time, def time.Duration) State {
	if def <= 0 {
		return State{}
	}
	r, err := turns(d, project, now)
	switch {
	case err != nil:
		return State{With: true, Since: now, Until: now.Add(def), Unread: err.Error()}
	case len(r.Unread) > 0:
		return State{With: true, Since: now, Until: now.Add(def), Unread: strings.Join(r.Unread, "; ")}
	}
	return Of(r.Events, agent, now, def)
}

// ReadAll is the state of each of agents at now, from one read of the spool.
func ReadAll(d paths.Dirs, project string, agents []string, now time.Time, def time.Duration) map[string]State {
	out := make(map[string]State, len(agents))
	if def <= 0 {
		return out
	}
	r, err := turns(d, project, now)
	unread := ""
	switch {
	case err != nil:
		unread = err.Error()
	case len(r.Unread) > 0:
		unread = strings.Join(r.Unread, "; ")
	}
	for _, a := range agents {
		if unread != "" {
			out[a] = State{With: true, Since: now, Until: now.Add(def), Unread: unread}
		} else if s := Of(r.Events, a, now, def); s.With {
			out[a] = s
		}
	}
	return out
}

// Withholds is whether notes, the agent's held ones in order, wait for a
// person: one carries a hold and the agent is focused on now. The hold is the
// default focus length the note was sent under, which a focus typed with no
// length of its own is read by. A spool it cannot read delivers, since a
// hold that never lifts loses the note's point as surely as a drop.
func Withholds(d paths.Dirs, project, agent string, notes []inbox.Note, now time.Time) bool {
	for _, n := range notes {
		if n.Hold == "" {
			continue
		}
		win, err := time.ParseDuration(n.Hold)
		if err != nil || win <= 0 {
			return false
		}
		s := Read(d, project, agent, now, win)
		return s.With && s.Unread == ""
	}
	return false
}
