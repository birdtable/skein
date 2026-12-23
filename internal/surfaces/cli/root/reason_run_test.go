package root

import (
	"io"
	"os"
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A run that fails ends on its reason line, last, on stderr: a command line
// skein could not read is usage, and says a retry won't help. A run that
// did what was asked says none, and stdout never carries one.
//
// What it costs when this fails: a script reading a failure finds no token
// to branch on, or a --json run's stdout ends on a line that is no object.
func TestAFailingRunEndsOnItsReasonLine(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for _, c := range []struct {
		args []string
		code int
		last string
	}{
		{[]string{"stauts"}, 2, "reason: usage · retry: no"},
		{[]string{"fleet", "show", "--bogus"}, 2, "reason: usage · retry: no"},
		{[]string{"--help"}, 0, ""},
	} {
		out, errOut, code := runStreams(t, c.args)
		name := "skein " + strings.Join(c.args, " ")
		if code != c.code {
			t.Errorf("%s exits %d, want %d", name, code, c.code)
		}
		if strings.Contains(out, "reason:") {
			t.Errorf("%s says its reason on stdout:\n%s", name, out)
		}
		lines := strings.Split(strings.TrimRight(errOut, "\n"), "\n")
		last := lines[len(lines)-1]
		switch {
		case c.last == "" && strings.Contains(errOut, "reason:"):
			t.Errorf("%s ends 0 and says a reason:\n%s", name, errOut)
		case c.last != "" && last != c.last:
			t.Errorf("%s ends stderr on %q, want %q:\n%s", name, last, c.last, errOut)
		}
	}
}

// runStreams is what Execute prints for args at a plain terminal, stdout
// and stderr apart, and its exit code.
func runStreams(t *testing.T, args []string) (string, string, int) {
	t.Helper()
	return runOn(t, look.Terminal{}, args)
}

// runOn is runStreams at a terminal that can do what term says.
func runOn(t *testing.T, term look.Terminal, args []string) (string, string, int) {
	t.Helper()
	pictureTerminal(t)
	painted(t, 0)
	terminal = func() look.Terminal { return term }
	was := os.Args
	os.Args = append([]string{"skein"}, args...)
	t.Cleanup(func() { os.Args = was })
	t.Cleanup(ui.Fresh) // a run leaves what it said of itself, which the next test would answer with
	read := func() (*os.File, chan string) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan string, 1)
		go func() {
			b, _ := io.ReadAll(r)
			done <- string(b)
		}()
		return w, done
	}
	wo, out := read()
	we, errOut := read()
	so, se := os.Stdout, os.Stderr //nolint:forbidigo // Execute prints to the process's streams; the test reads them as the binary's caller would
	os.Stdout, os.Stderr = wo, we  //nolint:forbidigo // as above
	code := Execute("dev", "")
	os.Stdout, os.Stderr = so, se //nolint:forbidigo // as above
	_, _ = wo.Close(), we.Close()
	return <-out, <-errOut, code
}
