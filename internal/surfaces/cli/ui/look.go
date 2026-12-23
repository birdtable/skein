package ui

// skein's look: the theme every command and the terminal app paint in, the
// words go-console says in skein's voice, the ground the colours are drawn
// for, and the page an unread command line ends on. go-console draws;
// what it draws in is decided here, and nowhere else names a colour.

import (
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// Theme is skein's colours, as its own ui drew them before go-console: the
// Contrast theme's fixed colours, and a grey for what the reader may skip
// rather than the terminal's faint.
func Theme() look.Theme {
	t := look.Contrast()
	t.Muted = look.Colour{Light: "#6b7078", Dark: "#8b9099"}
	return t
}

// Wordmark is the banner's block letters' two stops, teal to indigo, left to
// right, on each ground: the one place they are written. go-console blends
// them where the terminal has 256 colours or more, and draws the action
// colour, teal, with sixteen.
func Wordmark() *look.Gradient {
	return &look.Gradient{
		Dark:  [2]string{"#22d3ee", "#818cf8"},
		Light: [2]string{"#0e7490", "#4f46e5"},
	}
}

// DarkGround is whether the terminal's ground is dark. It is asked of the
// terminal only where a person is at it, since asking writes to it; with
// nobody to ask it is dark, lipgloss's default and the likelier terminal.
// Light by default would paint a dark terminal in the light half of the
// palette, bad at 2.58:1 on #1e1e1e.
func DarkGround(interactive bool, in, out *os.File) bool {
	return !interactive || lipgloss.HasDarkBackground(in, out)
}

// ErrorPage is what a command line skein could not read ends on: an unknown
// command, flag or argument count, which cobra words. Where stderr takes
// colour it is skein's page, a badge, the sentence and the help to try;
// anywhere else one line a log can grep. A command that chose its own
// ending never reaches it. go-console's own refusal is a closing word with a
// line to type, which is not how skein words a usage error (the page
// stays skein's).
//
// A verb that was given no name says so in its own words, with no badge: it is
// a sentence that names the verb already.
func ErrorPage(w io.Writer, err error, t look.Terminal) {
	if Cause.Load() == reasons.CauseNoName {
		_, _ = fmt.Fprintf(w, "%v\n", err) //nolint:errcheck // stderr is the last place a failure is said
		return
	}
	if !t.ErrColour {
		_, _ = fmt.Fprintf(w, "error: %v\n", err) //nolint:errcheck // stderr is the last place a failure is said
		return
	}
	half := func(c look.Colour) string {
		if t.Dark {
			return c.Dark
		}
		return c.Light
	}
	th := Theme()
	badge := lipgloss.NewStyle().Bold(true).Padding(0, 1).
		Foreground(lipgloss.Color("#ffffff")).Background(lipgloss.Color(half(th.Bad)))
	flag := lipgloss.NewStyle().Foreground(lipgloss.Color(half(th.Good)))
	var b strings.Builder
	b.WriteString("\n  " + badge.Render("ERROR") + "\n\n")
	for line := range strings.SplitSeq(err.Error(), "\n") {
		b.WriteString("  " + line + "\n")
	}
	b.WriteString("\n  Try" + flag.Render(" --help ") + "  for usage.\n\n")
	_, _ = io.WriteString(w, b.String()) //nolint:errcheck // as above
}

// Words is every sentence go-console says of its own, in skein's words.
func Words() look.Messages {
	return look.Messages{
		PlainHelp: "no live view or pager", AccessibleHelp: "questions as plain lines", YesHelp: "answer yes to every question",
		JSONHelp: "one JSON document on stdout", NoColorHelp: "no colour",
		Yes: "Yes", No: "No", AnsweredYes: "yes", AnsweredNo: "no", AnsweredYesBy: "yes, by %s",
		AnsweredYesAdvance: "yes, in advance", AnsweredYesTyped: "yes, typed %s", YesFlagName: "yes",
		TypeNameTitle: "Type %s to %s", TypeNameAdvance: "Or answer in advance with %s", TypeNameExactly: "type %s exactly",
		NobodyToAsk: "this would %s, and there is no terminal here to ask on", CouldNotAsk: "this would %s, and the question failed (%s)",
		CouldNotAskNothingDone: "%s, so nothing was done", FormNoTerminal: "this needs answers, and there is no terminal",
		FormNotAnswered: "nothing was answered", FormCouldNot: "the questions failed (%s)", DryWould: "would %s",
		LiveNothingChanged: "nothing was changed", LiveNotTheName: "that is not the name", LiveNothingSelected: "nothing is selected",
		LiveNothingToStepInto: "nothing to step into", LiveNoName: "this row has no name", LiveBack: "back from %s",
		HelpArgs: "[topic or command]", HelpShort: "Help about a command", HelpUnknownTopic: "Unknown help topic %#q",
		NameOnCommandLine: "Or name it on the command line: %s", AnswerWith: "Or answer with %s",
		MenuCouldNotShow: "could not show the menu (%s)", CouldNotAskFor: "could not ask for %s (%s)", MenuNothingPicked: "nothing was picked",
		InternalError: "the command stopped on an internal error", FollowFollowing: "following", FollowPaused: "paused",
		FollowKeys: " · ↑/↓ scroll · ctrl-c leave", PageKeys: "%3.0f%% · ↑/↓ scroll · q leave",
		HelpFlagHelp: "help for %s", HelpCommandArgs: "[command]", HelpAnyShort: "Help about any command", VersionLine: "version %s",
		ApplyHelp: "Do it (default: say what would change)", ApplyOffer: "Run it now?", ApplyInWords: "run it again with %s",
		PickMoreAbove: "%d more above", PickMoreBelow: "%d more below",
	}
}
