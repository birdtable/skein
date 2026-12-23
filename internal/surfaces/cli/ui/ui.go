// Package ui is skein's style layer: its theme, the words go-console
// says for it, the error page, the closing words, Die, Warn and Needed, and
// Name. go-console draws; what it draws in is decided here. Everything skein
// prints goes through go-console's session (internal/cli/cmd's Console), and
// so does what is here: the session is handed in by UseSession.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"

	look "github.com/birdtable/go-console/ui"
)

// session is what this package prints through: the one cmd.SetConsole made,
// or a plain one on the process's streams before it.
var session atomic.Pointer[look.Session] //nolint:gochecknoglobals // the one session, as cmd.SetConsole hands it

// UseSession makes s what the closing words and the refusals print through.
// cmd.SetConsole is its one caller, so this package and the commands print
// through the one session and share its blank line.
func UseSession(s *look.Session) { session.Store(s) }

// toErr writes text to the session's error stream. A failed write there has
// nowhere left to be said.
func toErr(text string) { toErrOf(current(), text) }

// toErrOf is toErr for the session s: os.Stderr as s reads it when it
// writes, or the stream s was made on.
func toErrOf(s *look.Session, text string) {
	_, w := s.Passthrough()
	_, _ = io.WriteString(w, text) //nolint:errcheck // stderr is the last place a failure is said
}

func current() *look.Session {
	if s := session.Load(); s != nil {
		return s
	}
	s := look.New()
	session.CompareAndSwap(nil, s)
	return session.Load()
}

// Warn says something went wrong that the run went on past, once a run where
// it folds its warnings (FoldWarnings).
func Warn(format string, a ...any) {
	if msg := plain(format, a); !repeated(msg) {
		WarnOn(current(), "%s", msg)
	}
}

// WarnOn is Warn through s, a fleet's own session.
func WarnOn(s *look.Session, format string, a ...any) {
	toErrOf(s, blockOn(s, "warning: ", s.Attn, plain(format, a)))
}

// Aside says one dim line on stderr, beside the answer on stdout, as a
// read that first had to start something does.
func Aside(line string) {
	if t := current().Terminal(); t.ErrColour && t.Colour {
		line = current().Note(line)
	}
	toErr(line + "\n")
}

// Needed says a prerequisite is missing: a setup step, not a fault. The
// exit is still 1.
func Needed(format string, a ...any) int {
	toErr(block("one more thing: ", current().Attn, plain(format, a)))
	return 1
}

// Died is the last failure Die printed, as the ending it is in the run log.
var Died atomic.Pointer[Ending] //nolint:gochecknoglobals // what this run stopped on, for the run log

// Die prints a failure, and under it the next step where one is known, and
// returns the exit code 1.
func Die(format string, a ...any) int {
	msg := plain(format, a)
	e := Failed(msg)
	Died.Store(&e)
	toErr(block("error: ", current().Bad, msg))
	if next := nextStep(msg, os.Geteuid(), os.Args); next != "" {
		toErr(block("", current().Note, next))
	}
	return 1
}

// nextStep is what to type after the two failures somebody new meets most, said
// once here rather than at every call that can meet them (Rook: a failure names
// what to do next): the
// permission the command needed and was not run with, and Docker not
// running. "" when the message is neither, or already says what to do.
func nextStep(msg string, euid int, args []string) string {
	low := strings.ToLower(msg)
	if strings.Contains(low, "sudo ") {
		return ""
	}
	switch {
	case strings.Contains(low, "docker daemon socket") && strings.Contains(low, "permission denied"):
		// Docker's own socket refused this account: the docker group, or sudo.
		return "your account cannot use Docker yet. Run it again with sudo:\n\n  " + again(args) +
			"\n\nor, after adding your account to the docker group, log out and back in so the docker group applies"
	case strings.Contains(low, "cannot connect to the docker daemon") || strings.Contains(low, "is the docker daemon running"):
		return "Docker is not running. See why, then start it:\n\n  sudo systemctl status docker\n  sudo systemctl start docker"
	case euid > 0 && (strings.Contains(low, "permission denied") || strings.Contains(low, "operation not permitted")):
		return "this needs root. Run it again as:\n\n  " + again(args)
	}
	return ""
}

// again is the command line this run was given, under sudo.
func again(args []string) string {
	if len(args) == 0 {
		return "sudo skein"
	}
	return "sudo skein " + strings.Join(args[1:], " ")
}

func plain(format string, a []any) string {
	if len(a) == 0 {
		return format
	}
	return fmt.Sprintf(format, a...)
}

// block is msg under label, its lines after the first indented to the
// label's width. The label is painted only where stderr takes colour, which
// is the session's Terminal's to say, not stdout's: `skein status >
// status.log` at a terminal paints its failures, and `2>err.log` writes
// no escapes.
func block(label string, paint func(string) string, msg string) string {
	return blockOn(current(), label, paint, msg)
}

// blockOn is block for the session s's terminal.
func blockOn(s *look.Session, label string, paint func(string) string, msg string) string {
	indent := strings.Repeat(" ", len(label))
	t := s.Terminal()
	var b strings.Builder
	for i, line := range strings.Split(msg, "\n") {
		switch {
		case i > 0:
			b.WriteString(indent)
		case t.ErrColour && t.Colour:
			b.WriteString(paint(label))
		default:
			b.WriteString(label)
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}
