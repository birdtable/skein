package claudebg

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// The words this test binary takes in place of a test run, to play a claude
// whose start leaves a child holding its streams: leavesArg is that claude,
// and holdsArg the child. Each is followed by the address the test listens
// at, where the child waits to be let go.
const (
	leavesArg = "claudebg-leaves-a-child"
	holdsArg  = "claudebg-holds-the-streams"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == holdsArg {
		holdsStreams(os.Args[2])
		return
	}
	if len(os.Args) == 3 && os.Args[1] == leavesArg {
		os.Exit(leaves(os.Args[2]))
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// leaves starts this binary again as the child that holds this process's
// streams, prints what claude --bg prints, and does not wait for the child.
func leaves(addr string) int {
	c := exec.CommandContext(context.Background(), os.Args[0], holdsArg, addr) //nolint:gosec // the test binary itself
	c.Env = testkit.Clean(os.Environ())
	c.Stdout, c.Stderr = os.Stdout, os.Stderr //nolint:forbidigo // the streams this process was given are what the child is left holding
	if err := c.Start(); err != nil {
		return 1
	}
	if _, err := io.WriteString(os.Stdout, "backgrounded \u00b7 0a1b2c3d \u00b7 held\n"); err != nil { //nolint:forbidigo // it plays claude, which answers on stdout
		return 1
	}
	return 0
}

// holdsStreams keeps the streams it was started with until the test listening at
// addr lets it go, or a minute has passed with no test left to.
func holdsStreams(addr string) {
	d := net.Dialer{Timeout: 10 * time.Second}
	c, err := d.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return
	}
	if err := c.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return
	}
	_, _ = c.Read(make([]byte, 1)) // let go, or the minute passed: either way it ends
}

// heldChild listens for the child a played claude leaves, and is the
// address the child is given. When the test ends it lets the child go and
// waits until its process has ended, since nothing can remove this binary
// while the child runs it.
func heldChild(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer l.Close() // nothing reads it again
		if tl, ok := l.(*net.TCPListener); ok {
			_ = tl.SetDeadline(time.Now().Add(15 * time.Second)) // a listener with no deadline waits as long
		}
		c, err := l.Accept()
		if err != nil {
			t.Errorf("the child that holds the streams never came: %v", err)
			return
		}
		defer c.Close()                                     // the child has ended
		_, _ = c.Write([]byte{1})                           // a child already gone needs no word
		_ = c.SetDeadline(time.Now().Add(15 * time.Second)) // as above
		_, _ = io.Copy(io.Discard, c)                       // the read ends when the child's process does
	})
	return l.Addr().String()
}

// testBinary is this test binary's path, which run takes in place of
// claude's.
func testBinary(t *testing.T) string {
	t.Helper()
	p, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return p
}
