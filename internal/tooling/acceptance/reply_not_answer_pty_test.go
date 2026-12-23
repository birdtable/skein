package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Through the binary at a terminal, asked as plain lines (ACCESSIBLE): init
// asks for the project's name, and a terminal's reply to a query skein sent
// (here DECRQM's answer for mode 2027) arrives before the question opens and
// again while it is open. The reply is dropped whole, so what is typed after
// it is the answer: the name is "acme", not the reply's bytes with it, and a
// reply before the "Apply?" does not turn the yes into anything else.
//
// What it costs when this fails: the reply's bytes are taken into the
// answer, so a name typed as 4 bytes reads as 17, the roster check refuses
// it and the question comes again, or a name is written that nobody typed.
func TestATerminalsQueryReplyIsNotThePromptsAnswer(t *testing.T) {
	t.Parallel()
	dir, env, _ := ungrown(t)
	env["ACCESSIBLE"] = "1"
	p := clitest.Pty(t, dir, env, 100, 30, "fleet", "init", "--agents", "1", "--repo", "me/acme")
	waitQuiet := func(want string) {
		t.Helper()
		if s, ok := p.WaitFor(20*time.Second, func(s string, idle time.Duration) bool {
			return strings.Contains(s, want) && idle >= 200*time.Millisecond
		}); !ok {
			t.Fatalf("the screen did not show %q, and go quiet, in 20 s:\n%s", want, s)
		}
	}
	send := func(s string) {
		t.Helper()
		if err := p.Send(s); err != nil {
			t.Fatal(err)
		}
	}
	const reply = "\x1b[?2027;0$y"
	send(reply)
	waitQuiet("The project's name")
	send(reply + "acme\r")
	waitQuiet("Apply?")
	if s := p.Screen(); strings.Contains(s, "a-z, 0-9") {
		t.Errorf("the reply was taken into the name, and the roster's check refused it:\n%s", s)
	}
	send(reply + "y\r")
	if code := p.Wait(); code != 0 {
		t.Errorf("exit %d, want 0:\n%s", code, p.Screen())
	}
	got, err := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatalf("a yes after the reply did not apply the dry run's line: %v\n%s", err, p.Screen())
	}
	if !regexp.MustCompile(`(?m)^fleet\s*=\s*"acme"$`).Match(got) {
		t.Errorf("skein.toml does not name the project the person typed:\n%s", got)
	}
}
