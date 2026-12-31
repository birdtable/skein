package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

func screenHas(want string) func(string, time.Duration) bool {
	return func(screen string, _ time.Duration) bool { return strings.Contains(screen, want) }
}

// Under a pty with TERM=xterm, what plain ssh gives, the app draws, takes the keyboard
// alone (no mouse event is sent) and quits on q with exit 0.
//
// What it costs when this fails: over ssh the app draws nothing, or needs a mouse or a
// terminal feature xterm lacks, or does not quit.
func TestPtyXterm(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$") //nolint:gosec // the test binary, run again as the child
	cmd.Env = []string{helperEnv + "=1", "TERM=xterm"}
	p, err := uitest.StartPty(ctx, cmd, 80, 24, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	if s, ok := p.WaitFor(20*time.Second, screenHas("quit")); !ok {
		t.Fatalf("the app drew no footer under TERM=xterm:\n%s", s)
	}
	if err := p.Send("q"); err != nil {
		t.Fatal(err)
	}
	if code := p.Wait(); code != 0 {
		t.Fatalf("q left the app with exit %d, want 0:\n%s", code, p.Screen())
	}
}

// Bare skein leaves the terminal as it found it, whichever way the app ends: q, ctrl+c
// as a key, or a SIGINT from outside. Arrow keys pressed in the app are read by it and
// none is echoed after, no terminal's answer to the app's questions lands under the
// prompt, and the line discipline is back in canonical mode with echo on, as stty reads
// it in the shell that ran the app.
//
// What it costs when this fails: after skein the shell prints ^[[A^[[B as a person
// types, or types nothing back at all, and they must run reset.
func TestPtyLeavesTheTerminalAsFound(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to run the app in: ", err) //nolint:forbidigo // tests.admission.5: the case reads the terminal through a shell, which a system may not have
	}
	if _, err := exec.LookPath("stty"); err != nil {
		t.Skip("no stty to read the terminal with: ", err) //nolint:forbidigo // tests.admission.5: stty is what reads the terminal the app left
	}
	for _, c := range []struct {
		name, quit string
		signal     bool
	}{
		{name: "q", quit: "q"},
		{name: "ctrl+c", quit: "\x03"},
		{name: "SIGINT", signal: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			t.Cleanup(cancel)
			// the shell runs the app, then reads the terminal the app left
			cmd := exec.CommandContext(ctx, sh, "-c", `"$0" -test.run='^$'; echo "exit $?"; stty -a; echo SKEIN-END`, os.Args[0]) //nolint:gosec // the test binary, run again as the child
			cmd.Env = []string{helperEnv + "=1", "TERM=xterm", "PATH=" + os.Getenv("PATH")}
			if c.signal {
				cmd.Env = append(cmd.Env, signalEnv+"=1")
			}
			// a race's report is drawn on the alternate screen and goes with
			// it, so the race detector writes it to a file
			races := filepath.Join(isolate.TempDir(t), "race")
			cmd.Env = append(cmd.Env, "GORACE=log_path="+filepath.ToSlash(races))
			p, err := uitest.StartPty(ctx, cmd, 80, 24, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(p.Close)
			if s, ok := p.WaitFor(20*time.Second, screenHas("quit")); !ok {
				t.Fatalf("the app drew no footer:\n%s", s)
			}
			if err := p.Send("\x1b[A\x1b[B\x1b[A\x1b[B"); err != nil {
				t.Fatal(err)
			}
			if c.quit != "" {
				if err := p.Send(c.quit); err != nil {
					t.Fatal(err)
				}
			}
			s, ok := p.WaitFor(20*time.Second, screenHas("SKEIN-END"))
			if !ok {
				t.Fatalf("the shell did not get the terminal back:\n%s", s)
			}
			if c.signal && strings.Contains(p.Scrollback()+p.Screen(), noSignal) {
				t.Skip("this system sends a process no interrupt:\n", s) //nolint:forbidigo // tests.admission.5: Windows sends a process no interrupt, so there is none to restore the terminal after
			}
			if code := p.Wait(); code != 0 {
				t.Fatalf("the shell ended %d, want 0:\n%s", code, s)
			}
			after := p.Scrollback() + "\n" + p.Screen()
			if !strings.Contains(after, "exit 0") {
				t.Errorf("the app did not end 0:\n%s", after)
				logs, err := filepath.Glob(races + ".*")
				if err != nil {
					t.Error(err)
				}
				for _, l := range logs {
					report, err := os.ReadFile(l)
					if err != nil {
						t.Error(err)
					}
					t.Logf("%s", report)
				}
			}
			for _, stray := range []string{"^[", "[A", "[B", "2026", "$y", "\x1b"} {
				if strings.Contains(after, stray) {
					t.Errorf("%q is left after the app:\n%s", stray, after)
				}
			}
			words := strings.Fields(after)
			for _, mode := range []string{"icanon", "echo"} {
				if !slices.Contains(words, mode) || slices.Contains(words, "-"+mode) {
					t.Errorf("stty does not read %s on after the app:\n%s", mode, after)
				}
			}
		})
	}
}
