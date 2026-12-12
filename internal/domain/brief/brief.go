// Package brief is what SessionStart tells a session skein started, at
// every start, resume, clear and compaction: who it is
// and whom it answers to, the question ladder, where it works, the phase
// and what it allows, its run log and NOW line, how to send messages, and
// the instructions of each config level. It is pure: Render takes what was
// read, and says what was not.
package brief

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Max is the brief's budget, spec.BriefMax: the most a roster's [brief]
// max_chars may cap it at, and its cap where the roster sets none.
const Max = spec.BriefMax

// Pickup names the plugin's pickup skill: the brief already carries
// what a fresh agent used to spend 23 to 84 seconds re-reading.
const Pickup = "this brief is what you read: the pickup skill says where to start, and what not to fetch again."

// Ladder is the question ladder in one line.
const Ladder = "disagree in a message, then follow it or escalate it one rung; never stall. A refusal on safety stays a refusal: say so to your lead in one message."

// Unattended is the reason the ask guard gives, word for word: a run
// with nobody at its prompt sends its questions up the ladder instead.
const Unattended = "unattended run: send your question up the ladder to your lead with SendMessage, state your recommended default, and carry on with it unless the work is irreversible."

// Recorded is the reason the ask guard gives a question it records, word
// for word: the agent is not left waiting at the dialog.
const Recorded = "unattended run: skein recorded your question, and no one is waiting at the dialog: carry on with your recommended default unless the work is irreversible; an answer comes back to you as a note."

// An Instruction is one level's Markdown, read.
type Instruction struct {
	Level string // machine, project, kind, agent
	Path  string // as config show prints it
	File  string // on disk, named when the text is cut
	Text  string
	Err   string // why it was not read
}

// Input is what Render needs, each part as it was read. A string left
// empty is unset; an Err field is a part that could not be read, never a
// guess.
type Input struct {
	Agent, Kind, Team string
	// Chain is who the agent answers to, its parent first, up to the
	// operator.
	Chain   []string
	Reports []string
	Summary string
	Card    string
	// RoleCard is the file Card names, read by the caller: carried whole
	// after the fixed lines and cut last. Its Path unset carries no card.
	RoleCard Instruction

	Phase, PhaseAllows string // phase.Reading's Line and Allows; "" for no [phase]
	MayAsk             bool   // false in an unattended phase the agent may not ask in
	// Records is an unattended phase that records the agent's question
	// instead of letting it wait for a person.
	Records bool

	Worktree, Branch string
	AddDirs          []string
	Scratch          string // the agent's scratch folder, outside the worktree
	Setup            string // what the worktree's setup step needs before a gate; "" while its outputs are current
	// SaveRef is the ref the agent's stand-down pushes its work to, the
	// project's save_ref for it, "" for none.
	SaveRef string

	LogWhere string // where the run logs are read from
	Log      string // the team's newest run log
	LogErr   string
	LogNote  string   // the log was read from an old fetch, and why
	Sync     []string // clones whose last fetch failed, each with why
	Hooks    []string // what its repo's git hooks need that its PATH lacks
	Now      string   // the NOW line, with where it is
	NowErr   string

	Inbound    string // accept, hold, refuse or ""
	NoPerson   bool   // skein.toml's [notify] operator = "none": no notice reaches a person
	MessageMax int
	// MessageWindow is what MessageMax and MessageCeiling count over, and
	// MessageCeiling the count past which a message is refused.
	MessageWindow  time.Duration
	MessageCeiling int
	Lead           string // whom a question goes to: the parent, or the operator

	Instructions []Instruction
}

// Render is the brief, under Max: Capped's text. The fixed lines come
// first; the instructions take what is left, general first, and a cut one
// says how much is left out and where it is.
func Render(in Input) string { return Capped(in, Max).Text }

// render is the brief under limit runes, and what the cut took out of it,
// in the order it was taken.
func render(in Input, limit int) (string, []Dropped) {
	var dropped []Dropped
	var b strings.Builder
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%-16s %s\n", k, v)
		}
	}
	if in.Phase != "" {
		line("phase", in.Phase)
		line("phase allows", in.PhaseAllows)
	}
	who := in.Agent + ", " + in.Kind
	if in.Team != "" {
		who += " on " + in.Team
	}
	if len(in.Chain) > 0 {
		if in.Chain[0] == "operator" {
			who += ", reporting to the operator"
		} else {
			who += ", reporting to " + in.Chain[0]
		}
	}
	line("you are", who)
	line("contract", strconv.Itoa(Contract))
	summary := summaryOf(in.Summary)
	if summary != in.Summary {
		dropped = append(dropped, Dropped{Part: PartSummary, Bytes: len(in.Summary) - len(summary) + len("…"),
			Reason: fmt.Sprintf("over the %d characters a summary may carry; the card holds it whole", SummaryMax)})
	}
	line("responsible for", summary)
	line("reporting to you", strings.Join(in.Reports, ", "))
	if len(in.Chain) > 0 {
		line("chain", strings.Join(append([]string{in.Agent}, in.Chain...), " -> "))
	}
	line("card", in.Card)
	line("the ladder", Ladder)
	switch {
	case in.Records:
		line("questions", "AskUserQuestion is recorded in this phase, not asked. "+Recorded)
	case !in.MayAsk && strings.HasPrefix(in.Phase, "unread"):
		line("questions", "AskUserQuestion is refused while the phase can't be read. "+Unattended)
	case !in.MayAsk:
		line("questions", "AskUserQuestion is refused in this phase. "+Unattended)
	}
	if in.Worktree != "" {
		w := "You work in " + in.Worktree
		if in.Branch != "" {
			w += " (branch " + in.Branch + ")"
		}
		line("folder", w+".")
		if len(in.AddDirs) > 0 {
			line("", "You may also read and edit: "+strings.Join(in.AddDirs, ", ")+".")
		}
		line("", "Work only here. Don't create, enter or switch worktrees, and don't work in the main clone.")
	}
	if in.Scratch != "" {
		line("scratch", in.Scratch+": notes, drafts and throwaway files go here, never in the worktree, where unsaved work stops a stand-down.")
	}
	if in.Setup != "" {
		line("setup", in.Setup)
	}
	if in.SaveRef != "" {
		line("save ref", "a stand-down pushes your work to "+in.SaveRef+", with `git push origin HEAD:"+in.SaveRef+"`. The repo's push gate lets this ref through, so the push needs nothing added to it.")
	}
	switch {
	case in.LogErr != "":
		line("log", "unread: "+in.LogErr)
	case in.Log != "":
		l := in.Log + " (" + in.LogWhere + "). Write your NOW line there as you work, with `skein log now \"<text>\" --apply` and no git: it is written as " + in.Agent + ". Cite a ticket, a sha or a decision, never HEAD."
		if in.LogNote != "" {
			l += " Careful: " + in.LogNote + "."
		}
		line("log", l)
	}
	switch {
	case in.NowErr != "":
		line("left off", "unread: "+in.NowErr)
	case in.Now != "":
		line("left off", in.Now)
	case in.Log != "":
		line("left off", "no NOW ("+in.Agent+"): line on the default branch yet. A line pushed only to a branch is not read.")
	}
	lead := in.Lead
	if lead == "" {
		lead = "your lead"
	}
	for _, s := range in.Sync {
		line("not synced", s+" The roster and the phase you read may be old; tell "+lead+".")
	}
	hookLines(in.Hooks, lead, line)
	line("pickup", Pickup)
	msg := "batch them: one message per checkpoint, and no reply that only acknowledges."
	if in.MessageMax > 0 && in.MessageWindow > 0 {
		msg += fmt.Sprintf(" Past %d to one agent in %s, the rest wait in its inbox", in.MessageMax, span(in.MessageWindow))
		if in.MessageCeiling > in.MessageMax {
			msg += fmt.Sprintf("; the %s is refused", ordinal(in.MessageCeiling+1))
		}
		msg += "."
	}
	if in.Lead != "" {
		msg += " Questions and findings go to " + in.Lead + "."
	}
	line("messages", msg)
	line("", "To reach a teammate, run `skein send <name> <text> --apply`: it goes by the teammate's inbox, so a second session of the same name never makes it ambiguous, and it wakes a teammate who is asleep. SendMessage reaches one that runs, and skein holds it for one that is down; when it answers that two agents are named <name>, send to `<name> [ref]` with the ref ListAgents shows.")
	switch in.Inbound {
	case "hold":
		line("", "Your inbound messages are held: each shows as a notice and none starts a turn. Read them at your next checkpoint.")
	case "refuse":
		line("", "Messages from other sessions are refused: none reaches you.")
	}
	if in.NoPerson {
		line("notices", "to a person: none, by skein.toml")
	}
	fixed := b.String()
	if in.RoleCard.Path != "" {
		return carded(in, fixed, limit, dropped)
	}
	if utf8.RuneCountInString(fixed) > limit {
		kept := cut(fixed, limit)
		dropped = append(dropped, Dropped{Part: PartFixed, Bytes: len(fixed) - len(kept),
			Reason: fmt.Sprintf("the fixed lines pass the cap of %d characters; their end is cut", limit)})
		for _, x := range in.Instructions {
			dropped = append(dropped, whole(x, "no room: the fixed lines fill the cap"))
		}
		return kept, dropped
	}
	text, more := instructions(in.Instructions, limit-utf8.RuneCountInString(fixed))
	return fixed + text, append(dropped, more...)
}

// instructions are each level's text under budget runes, general first,
// and what was left out of them.
func instructions(ins []Instruction, budget int) (string, []Dropped) {
	var dropped []Dropped
	var b strings.Builder
	for i, in := range ins {
		head, body := headBody(in)
		left := budget - utf8.RuneCountInString(b.String())
		all := head + body
		if utf8.RuneCountInString(all) <= left {
			b.WriteString(all)
			continue
		}
		more := len(ins) - i - 1
		note := fmt.Sprintf("[cut: %d more characters of %s; read %s]\n", utf8.RuneCountInString(body), in.Path, in.File)
		if more > 0 {
			note = fmt.Sprintf("[cut: the rest of %s and %d more instruction files; read %s]\n", in.Path, more, in.File)
		}
		room := left - utf8.RuneCountInString(head) - utf8.RuneCountInString(note) - 2
		switch {
		case room > 0:
			kept := cut(body, room)
			note = fmt.Sprintf("[cut: %d more characters of %s; read %s]\n", utf8.RuneCountInString(body)-utf8.RuneCountInString(kept), in.Path, in.File)
			if more > 0 {
				note = fmt.Sprintf("[cut: the rest of %s and %d more instruction files; read %s]\n", in.Path, more, in.File)
			}
			b.WriteString(head + kept + "\n" + note)
			dropped = append(dropped, Dropped{Part: part(in), Bytes: len(body) - len(kept),
				Reason: fmt.Sprintf("cut at the cap: %d more characters; read %s", utf8.RuneCountInString(body)-utf8.RuneCountInString(kept), in.File)})
		case utf8.RuneCountInString(note)+1 <= left:
			b.WriteString("\n" + note)
			dropped = append(dropped, whole(in, "no room for any of it at the cap; the cut note names "+in.File))
		default:
			dropped = append(dropped, whole(in, "no room at the cap, not even for the cut note"))
		}
		for _, x := range ins[i+1:] {
			dropped = append(dropped, whole(x, "no room after "+in.Path+" was cut"))
		}
		break
	}
	out := b.String()
	if utf8.RuneCountInString(out) > budget {
		kept := cut(out, budget)
		dropped = append(dropped, Dropped{Part: PartEnd, Bytes: len(out) - len(kept), Reason: "the cut note passes the cap; its end is cut"})
		return kept, dropped
	}
	return out, dropped
}

// SummaryMax is the most of a role card's summary the brief carries. The fixed
// lines are cut from their end when they pass Max, so a summary as long as a
// rulebook would push the card's path, the line after it, out of the brief,
// where the pickup skill sends the agent to read the card.
const SummaryMax = 400

// summaryOf is s as the brief carries it: whole to SummaryMax runes, else cut
// there with an ellipsis.
func summaryOf(s string) string {
	if utf8.RuneCountInString(s) <= SummaryMax {
		return s
	}
	return cut(s, SummaryMax-1) + "…"
}

// cut is s's first n runes.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

func ordinal(n int) string {
	switch {
	case n%100 >= 11 && n%100 <= 13:
		return fmt.Sprintf("%dth", n)
	case n%10 == 1:
		return fmt.Sprintf("%dst", n)
	case n%10 == 2:
		return fmt.Sprintf("%dnd", n)
	case n%10 == 3:
		return fmt.Sprintf("%drd", n)
	}
	return fmt.Sprintf("%dth", n)
}

// span is d in words, "10 minutes", for a window set in whole minutes, and
// as Go writes it otherwise.
func span(d time.Duration) string {
	switch {
	case d == time.Minute:
		return "1 minute"
	case d%time.Minute == 0:
		return fmt.Sprintf("%d minutes", d/time.Minute)
	}
	return d.String()
}
