package root

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	look "github.com/birdtable/go-console/ui"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/screens"
)

// The README's first picture is bare skein off a terminal: the banner, then
// the help, as Execute prints them. The only test here that runs Execute, so
// the banner is not drawn yet when it does.
//
// What it costs when this fails: the README's help is not what skein prints.
func TestTheREADMEsHelpScreenIsWhatSkeinPrints(t *testing.T) {
	helpScreen(t)
}

// The help screen is drawn the same on a second run in one process (`go test -count=2`
// took it without the banner, which is drawn once per process). This draws it three times in
// one, so the guard holds under any -count.
//
// What it costs when this fails: a test that can't repeat hides state the tests share, and
// -count=2 or a rerun in one process fails on a picture that is right.
func TestTheHelpScreenIsTheSameOnEveryRunInOneProcess(t *testing.T) {
	for range 3 {
		helpScreen(t)
	}
}

func helpScreen(t *testing.T) {
	t.Helper()
	ownRun(t)
	pictureTerminal(t)
	painted(t, screens.Width)
	args := os.Args
	os.Args = []string{"skein"}
	t.Cleanup(func() { os.Args = args })

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	so, se := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	code := Execute("dev", "")
	os.Stdout, os.Stderr = so, se
	_ = w.Close()
	out := <-done
	if code != 0 || !strings.Contains(out, "\x1b[") || !strings.Contains(out, "An action acts; -n/--dry-run previews") {
		t.Fatalf("skein exited %d:\n%s", code, out)
	}
	screens.Keep(t, "skein", "skein", out)
}

// pictureTerminal is the terminal the README's pictures are drawn on,
// whatever terminal runs the test: truecolor in an xterm, outside tmux.
// The colours are read from the environment, so a caller in tmux would
// otherwise draw the help in 256 colours.
func pictureTerminal(t *testing.T) {
	t.Helper()
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("TERM", "xterm-256color")
	for _, k := range []string{"NO_COLOR", "CI", "TMUX", "TERM_PROGRAM", "TERM_PROGRAM_VERSION"} {
		t.Setenv(k, "") // restored after the test
		_ = os.Unsetenv(k)
	}
}

// Run from a pane in tmux (TERM=tmux-256color, TMUX set), the help
// screen test read the caller's terminal and failed against the README's
// picture. The picture's terminal is the test's own.
//
// What it costs when this fails: make check fails for every agent skein
// starts in tmux, and passes for the same tree in any other terminal.
func TestThePicturesTerminalIsNotTheCallers(t *testing.T) {
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("TMUX", "/tmp/tmux-501/default,4242,0")
	t.Setenv("TERM_PROGRAM", "tmux")
	t.Setenv("COLORTERM", "")
	want := colorprofile.TrueColor
	if got := colorprofile.Env(os.Environ()); got == want { // not a child's environment
		t.Fatalf("the caller's tmux already reads %v, so this test proves nothing", got)
	}
	pictureTerminal(t)
	if got := colorprofile.Env(os.Environ()); got != want { // not a child's environment
		t.Errorf("under a caller in tmux the picture's terminal is %v, want %v", got, want)
	}
}

// painted makes the run's terminal a painted one at width cells, as a
// picture is drawn, for t.
func painted(t *testing.T, width int) {
	t.Helper()
	useConsole(t, cmd.Console()) // Execute sets the run's own, which goes after
	was, ran := terminal, ui.Run
	t.Cleanup(func() { terminal = was; ui.Run = ran }) // the run's own flags go too: a -q left on would quiet the next test
	terminal = func() look.Terminal {
		return look.Terminal{Colour: true, ErrColour: true, ColourBits: 24, Width: width, Unicode: true}
	}
}
