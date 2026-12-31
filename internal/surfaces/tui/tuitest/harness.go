// Package tuitest draws a screen of the terminal app over the made-up machine
// (internal/tooling/readtest) through go-console's uitest, and holds it: one golden
// frame at 80 by 24, and at 120 by 40 and 200 by 50 what any size must keep. A
// screen's test names the screen and hands in readtest.Config(t): only a test file
// may import internal/tooling. A person writes a golden with
// `go test ./internal/surfaces/tui/... -update` and reads the diff; no gate passes it.
package tuitest

import (
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/view/read"
)

// Screen is a screen of the terminal app as uitest drives it.
type Screen = uitest.Model

// New builds a screen over what a reader reads.
type New func(read.Config) Screen

// Draw builds a screen over cfg and draws it at w by h after keys (uitest.Key's
// names). readtest.Config sets XDG_STATE_HOME, so a test that draws over it is
// never parallel.
func Draw(cfg read.Config, build New, w, h int, keys ...string) uitest.Result {
	return uitest.Run(uitest.ModelScreen(build(cfg)), w, h, keys...)
}

// untilFor is how long Until waits: a hang's limit, never a screen's.
const untilFor = 30 * time.Second

// Until sizes s w by h and runs its first commands, and those they lead to, as
// its program does, however long each takes, until done says so of its frame.
// It returns the last frame, stripped of its styling, once every command it
// started has ended, but for the timers, so no read of the screen's is still
// running when it returns.
func Until(s Screen, w, h int, done func(frame string) bool) string {
	msgs := make(chan tea.Msg)
	over := make(chan struct{})
	var reads sync.WaitGroup
	defer reads.Wait() // one that never ends is a hang, which go test's timeout reports
	defer close(over)  // runs first: a command that has answered is not kept waiting
	run := func(c tea.Cmd) {
		if c == nil {
			return
		}
		send := func() {
			select {
			case msgs <- c():
			case <-over:
			}
		}
		if timer(c) {
			go send() // it is left to fire: waiting for it would hold every screen test its interval
			return
		}
		reads.Go(send)
	}
	run(s.Init())
	run(s.Update(tea.WindowSizeMsg{Width: w, Height: h}))
	late := time.After(untilFor)
	for !done(ansi.Strip(s.View())) {
		select {
		case msg := <-msgs:
			if all, ok := msg.(tea.BatchMsg); ok {
				for _, c := range all {
					run(c)
				}
				continue
			}
			run(s.Update(msg))
		case <-late:
			return ansi.Strip(s.View())
		}
	}
	return ansi.Strip(s.View())
}

// timer is whether c waits for a time and reads nothing: tea.Tick's and
// tea.Every's, told by the name of the function, wherever it was inlined.
func timer(c tea.Cmd) bool {
	name := runtime.FuncForPC(reflect.ValueOf(c).Pointer()).Name()
	return strings.Contains(name, ".Tick.") || strings.Contains(name, ".Every.")
}

// Check holds the screen name: at 80 by 24 against testdata/<name>-80.golden, and
// at 120 by 40 and 200 by 50 no line past the width, no row past the height, the
// same rows as at 80 and every border in one column.
func Check(t *testing.T, name string, cfg read.Config, build New, keys ...string) {
	t.Helper()
	at80 := Draw(cfg, build, 80, 24, keys...).Frame
	uitest.Golden(t, name+"-80", at80)
	for _, size := range [][2]int{{80, 24}, {120, 40}, {200, 50}} {
		frame := at80
		if size[0] != 80 {
			frame = Draw(cfg, build, size[0], size[1], keys...).Frame
		}
		for _, fault := range Faults(frame, size[0], size[1]) {
			t.Errorf("%s at %dx%d: %s", name, size[0], size[1], fault)
		}
		if got, want := Rows(frame), Rows(at80); !slices.Equal(got, want) {
			t.Errorf("%s at %dx%d draws the rows %q, at 80x24 %q", name, size[0], size[1], got, want)
		}
	}
}

// Faults is what is wrong with a frame at w by h: a line past the width, a row
// past the height, a character that did not decode, a table border out of line.
func Faults(frame string, w, h int) []string {
	var out []string
	lines := strings.Split(frame, "\n")
	if len(lines) > h {
		out = append(out, "the frame is "+itoa(len(lines))+" rows")
	}
	border := -1
	for i, l := range lines {
		if n := ansi.StringWidth(l); n > w {
			out = append(out, "row "+itoa(i+1)+" is "+itoa(n)+" cells wide")
		}
		if strings.ContainsRune(l, '�') {
			out = append(out, "row "+itoa(i+1)+" holds a character that did not decode")
		}
		if at := strings.IndexAny(l, "│┼"); at >= 0 {
			col := ansi.StringWidth(l[:at])
			if border >= 0 && col != border {
				out = append(out, "row "+itoa(i+1)+" has its first border at column "+itoa(col)+", not "+itoa(border))
			}
			border = col
		}
	}
	return out
}

// Rows is each line's first word, a line of borders or blanks left out: what
// a frame is about, whatever its width.
func Rows(frame string) []string {
	var out []string
	for l := range strings.SplitSeq(frame, "\n") {
		f := strings.Fields(l)
		if len(f) > 0 && strings.Trim(f[0], "│┼─╭╮╰╯") != "" {
			out = append(out, f[0])
		}
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }
