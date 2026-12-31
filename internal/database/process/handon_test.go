package process_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// writeHandedOn is the last argument of the test binary run as the process a
// connection is handed to, as file 3.
const writeHandedOn = "write-on-fd-3"

// The process a write is counted as is the one that connected, read once as
// the connection is taken: a process the connection is handed to afterwards
// writes as that one, and is asked about the lock as that one, though macOS
// would name it if it were asked again. So the grant keeps out mistakes, and
// not a program of the same account that the Engine gives its connection.
//
// What it costs when this fails: a write is judged by whoever touched the
// socket last, and the Engine is refused its own connection.
func TestAConnectionHandedOnWritesAsItsConnector(t *testing.T) {
	if os.Args[len(os.Args)-1] == writeHandedOn {
		writeOnFile3(t)
		return
	}
	t.Parallel()
	if !peer.NamesProcess() {
		t.Skip("this system names no process for a socket's peer") //nolint:forbidigo // Windows names none
	}
	db := &written{}
	var installed sync.Map
	installed.Store(os.Getpid(), true)
	p := serve(t, process.Config{Databases: db, Waiting: func() (int, error) { return 0, nil }, Machine: "box",
		Installed: func(_ context.Context, pid int) (bool, error) {
			_, ok := installed.Load(pid)
			return ok, nil
		}})
	path := filepath.Join(p.config.State, spec.EngineLockName)
	l, err := lock.Wait(t.Context(), path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note("the test's"); err != nil {
		t.Fatal(err)
	}

	addr, err := os.ReadFile(filepath.Join(p.config.State, spec.DatabaseSocketFolder, spec.DatabaseSocketRecord))
	if err != nil {
		t.Fatal(err)
	}
	c, err := dial.Local(t.Context(), strings.TrimSpace(string(addr)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if answer := writeOn(t, c, 1); strings.Contains(answer, "may not write") {
		t.Fatalf("the lock's holder was answered %s", answer)
	}
	f, err := c.(*net.UnixConn).File()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", writeHandedOn) //nolint:gosec // G204, G702: this test binary, run as the other process
	child.Env = testkit.Clean(os.Environ())
	child.ExtraFiles = []*os.File{f}
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("the process the connection was handed to: %v\n%s", err, out)
	}
	if drops, grants := db.seen(); len(drops) != 2 || len(grants) != 1 {
		t.Errorf("a write on the connection handed on left writes %v and lines %v, want both stored as the connector's\n%s", drops, grants, out)
	}
}

// writeOnFile3 writes on the connection the test handed this process.
func writeOnFile3(t *testing.T) {
	t.Helper()
	c, err := net.FileConn(os.NewFile(3, "handed on"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	t.Log(writeOn(t, c, 2))
}

// writeOn sends the write numbered number on c, and is its answer.
func writeOn(t *testing.T, c net.Conn, number int) string {
	t.Helper()
	body := `{"name":"DropStart","version":` + strconv.Itoa(spec.DatabaseMessagesVersion) + `,"run":"a run","number":` + strconv.Itoa(number) + `,"args":["acme","box","hub"]}`
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+spec.DatabaseProgram+spec.DatabaseWritePath+"fleet-acme", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Write(c); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
