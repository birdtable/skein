package root

import (
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Plain output (a pipe, NO_COLOR, TERM=dumb) carries every fact the coloured
// output does: the help, a command line skein could not read and a refusal
// of its arguments, each run through Execute as the binary runs it, once
// painted and once plain. Each line the plain run prints stands in the
// painted one with its escapes taken out, the plain page's "error: " aside,
// which the painted page says with its badge, and the banner's name, which
// it draws as the wordmark.
//
// What it costs when this fails: a script or a screen reader reading a pipe
// misses what a person at a terminal is told, or the painted page drops a
// fact the plain one keeps.
func TestPlainOutputCarriesWhatColourDoes(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for _, args := range [][]string{{"--help"}, {"stauts"}, {"agent", "start"}, {"fleet", "show", "--bogus"}} {
		plain := run(t, look.Terminal{}, args)
		painted := run(t, look.Terminal{Colour: true, ErrColour: true, ColourBits: 24, Width: 100, Unicode: true}, args)
		// a verb given no name answers in one sentence, which has no colour
		if !strings.Contains(painted, "\x1b[") && !strings.Contains(plain, "name an agent.") {
			t.Errorf("skein %s painted nothing:\n%s", strings.Join(args, " "), painted)
		}
		bare := words(unpaint.ReplaceAllString(painted, ""))
		for line := range strings.SplitSeq(plain, "\n") {
			if strings.Contains(line, "\x1b") {
				t.Errorf("skein %s plain carries an escape: %q", strings.Join(args, " "), line)
			}
			// the banner's plain line names skein and its build, which the
			// painted one draws as the wordmark beside the build
			if words(line) == "skein dev" && strings.Contains(bare, " dev ") {
				continue
			}
			if fact := words(strings.TrimPrefix(line, "error: ")); fact != "" && !strings.Contains(bare, fact) {
				t.Errorf("skein %s: plain says %q, which the painted output does not:\n%s", strings.Join(args, " "), fact, bare)
			}
		}
	}
}

// unpaint is a colour, or a question asked of the terminal, as escapes.
var unpaint = regexp.MustCompile(`\x1b\[[0-9;:?]*[a-zA-Z]|\x1b\][^\x07]*\x07`)

// words is s on one line, a space between words: help wraps at the width,
// and the plain and painted runs have two.
func words(s string) string { return strings.Join(strings.Fields(s), " ") }

// run is what Execute prints for args on t, stdout and stderr together.
func run(t *testing.T, term look.Terminal, args []string) string {
	t.Helper()
	pictureTerminal(t)
	painted(t, term.Width)
	terminal = func() look.Terminal { return term }
	was := os.Args
	os.Args = append([]string{"skein"}, args...)
	t.Cleanup(func() { os.Args = was })
	t.Cleanup(ui.Fresh) // a run leaves what it said of itself, which the next test would answer with
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	so, se := os.Stdout, os.Stderr //nolint:forbidigo // Execute prints to the process's streams; the test reads them as the binary's caller would
	os.Stdout, os.Stderr = w, w    //nolint:forbidigo // as above
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	Execute("dev", "")
	os.Stdout, os.Stderr = so, se //nolint:forbidigo // as above
	_ = w.Close()
	return <-done
}
