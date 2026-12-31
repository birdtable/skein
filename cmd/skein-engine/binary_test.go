package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// program is the program, compiled once for the package, in its place beside
// skein-database once TestMain has run (placeBoth).
var program = testkit.Build("cmd/skein-engine") //nolint:gochecknoglobals // one build per process

// listenSaid opens the line the Engine says once it listens, before its
// socket's path.
const listenSaid = "skein-engine: listening at "

// listening starts b bare, under a deadline, and waits for its listening
// line: the running program and its socket's path (listened).
func listening(t *testing.T, b *testkit.Binary) (*testkit.Running, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	p, err := b.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// ended and waited for before the case's folder goes: a cleanup runs
	// before the ones registered ahead of it, ShortDir's removal, and a
	// system may refuse to remove the lock a live Engine holds open
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	return p, addr
}

// listened reads s, p's error stream, to its listening line, and is the
// socket's path and the lines said before it. A system the program can't
// start on, with no Unix socket or no cgo for skein-database, skips the test; any other start
// that ends before it listens fails it, with what it said.
func listened(t *testing.T, p *testkit.Running, s *bufio.Scanner) (string, []string) {
	t.Helper()
	addr, before, ok := listenLine(s)
	if !ok {
		r := p.Wait()
		if r.Code == 1 && (strings.Contains(r.Stderr, door.ErrNotHere.Error()) || strings.Contains(r.Stderr, "built without cgo")) {
			t.Skipf("it can't start on this system, and said why: %s", r.Stderr) //nolint:forbidigo // tests.admission.5: a system without a Unix socket or cgo refuses the start, and its line is what this holds
		}
		t.Fatalf("a bare start: code %d, and no listening line:\n%s", r.Code, r.Out())
	}
	return addr, before
}

// listenLine reads s to the Engine's listening line, and is the socket's path
// in it and the lines said before it: a notice may come first, as a write
// held past store.SlowWrite says so on a loaded machine. It is false when s
// ends with no listening line, the Engine ended.
func listenLine(s *bufio.Scanner) (string, []string, bool) {
	var before []string
	for s.Scan() {
		if _, addr, ok := strings.Cut(s.Text(), listenSaid); ok {
			return addr, before, true
		}
		before = append(before, s.Text())
	}
	return "", before, false
}

// The Engine's listening line is found after a notice it says first, a write
// held past store.SlowWrite on a loaded machine, while it runs on with its
// stream open; an Engine whose stream ends with no listening line has not
// listened, and every line it said is kept.
//
// What it costs when this fails: a test of the Engine on a loaded runner
// reads a slow write's notice as a bare start, waits out its minute for an
// Engine that listens, and fails a drain over an Engine that did right.
func TestTheListeningLineIsFoundAfterANotice(t *testing.T) {
	t.Parallel()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	go func() {
		_, _ = io.WriteString(w, "skein-engine: acme's writer was held 310ms by store.(*Writer).Append\n"+ // the pipe is the test's own, closed at its end
			listenSaid+"/box/acme/engine.sock\nskein-engine: acme's loop starts\n")
	}()
	addr, before, ok := listenLine(bufio.NewScanner(r))
	if !ok || addr != "/box/acme/engine.sock" || len(before) != 1 || !strings.Contains(before[0], "writer was held") {
		t.Errorf("a notice first: %q, said before %q, listened %t; want /box/acme/engine.sock after the notice", addr, before, ok)
	}
	addr, before, ok = listenLine(bufio.NewScanner(strings.NewReader("skein-engine: acme's writer was held 310ms\nskein-engine: the store can't be opened\n")))
	if ok || addr != "" || len(before) != 2 {
		t.Errorf("an Engine that ended with no listening line: %q, said %q, listened %t; want no listening and both lines", addr, before, ok)
	}
}

// built is the program run in a home of t's own, short enough for a socket's
// path, with a run folder of its own there, and that home.
func built(t *testing.T) (*testkit.Binary, string) {
	t.Helper()
	home := testkit.ShortDir(t)
	return program.Env(placedPairs(t, home)...), home
}

// builtForRounds is built for a case whose Engine makes real rounds: its
// machine.toml turns the disk floor off, or the free disk of the machine the
// tests run on decides whether an agent starts.
func builtForRounds(t *testing.T) (*testkit.Binary, string) {
	t.Helper()
	b, home := built(t)
	enginetest.MachineOfItsOwn(t, map[string]string{clitest.VarConfig: filepath.Dir(foldersIn(t, envIn(t, home)).Config)})
	return b, home
}

// The Engine alone chooses its socket's folder, from its own environment,
// and records the socket in the state folder: started with a temp folder
// of its own and no run folder, it listens in that temp folder, and a
// client in this process, whose temp folder is another, reaches it through
// the state folder alone.
//
// What it costs when this fails: every skein agent has a temp folder of its
// own, so an agent's command reads the Engine as down and starts it again,
// and a unit written from an agent's shell keeps a folder prune may empty.
func TestAClientWithAnotherTempFolderReachesTheEngine(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	tmp := filepath.Join(home, "t")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	temp, err := proc.TempEnv(tmp)
	if err != nil {
		t.Fatal(err)
	}
	b := program.Env(placedPairs(t, home)...).Env(temp...)
	if vars := folderVars(t); vars.Run != vars.State { // where one variable places them all there is no run folder to take away
		b = b.Env(vars.Run + "=")
	}
	p, addr := listening(t, b)
	resolved, err := filepath.EvalSymlinks(tmp) // the door answers with its folder's real path
	if err != nil {
		t.Fatal(err)
	}
	if !aPipe(t, addr) && !strings.HasPrefix(addr, resolved+string(filepath.Separator)) {
		t.Errorf("it listened at %s, not in its own temp folder %s", addr, resolved)
	}
	if err := engineclient.At(stateIn(t, home)).Up(t.Context()); err != nil {
		t.Errorf("a client with another temp folder: %v, want the Engine up", err)
	}
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 {
		t.Errorf("a signal: code %d, want 0:\n%s", r.Code, r.Out())
	}
}

// The program as a person runs it, through main and go-console, where the
// tests of run never reach: an argument is refused with its line and code 2,
// and a bare start listens, and stops on a signal with code 0, its socket
// gone.
//
// What it costs when this fails: skein-engine ends 1 and says nothing,
// whatever it is given, and nobody can tell why it is not up.
func TestTheProgramSaysWhatItDoesWhenRun(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	r := b.Run("foo")
	if r.Code != 2 || !strings.Contains(r.Stderr, "skein-engine: takes no arguments") {
		t.Errorf("skein-engine foo: code %d, want 2 with its line:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Dir(stateIn(t, home))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an argument refused made the state folder: %v", err)
	}

	p, addr := listening(t, b)
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 || !strings.Contains(r.Stderr, "skein-engine: stopped") {
		t.Errorf("a signal: code %d, want 0 and its stopped line:\n%s", r.Code, r.Out())
	}
	if want := filepath.Join(door.Folder, door.Name); !aPipe(t, addr) && !strings.HasSuffix(addr, want) {
		t.Errorf("it listened at %s, not at its run folder's %s", addr, want)
	}
	if _, err := os.Stat(addr); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket outlived the stop: %v", err)
	}
}

// up asks the engine at the socket addr whether it is up: the answer's
// status and the contract it speaks.
func up(t *testing.T, addr string) (int, spec.EngineUp) {
	t.Helper()
	dialAt := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dialAt}, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine"+door.UpPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("are you up: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var u spec.EngineUp
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		t.Fatalf("are you up: %v", err)
	}
	return resp.StatusCode, u
}

// One engine runs for a user: the engine's lock in skein's state folder,
// taken before the machine's database opens or the socket listens. A
// second skein-engine in the same home is refused before it listens, ends
// 3, skein's busy, and says which process holds the lock, as the lock's
// note names it; the first goes on answering "are you up".
//
// What it costs when this fails: two engines of one user each own fleets
// and answer on one socket's path, nobody knows which one a call reached,
// and the refusal that remains is a database's, naming no engine.
func TestASecondEngineOfTheUserIsRefused(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	first, addr := listening(t, b)
	defer func() {
		if err := first.Interrupt(); err != nil {
			t.Error(err)
		}
		if r := first.Wait(); r.Code != 0 {
			t.Errorf("the first's stop: code %d:\n%s", r.Code, r.Out())
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	second, err := b.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if addr, _, ok := listenLine(bufio.NewScanner(second.Stderr())); ok {
		_ = second.Interrupt()
		t.Fatalf("a second engine of the same user listens at %s", addr)
	}
	r := second.Wait()
	held := filepath.Join(stateIn(t, home), process.LockName)
	h, _, err := lock.Holder(held + ".note")
	if err != nil || h.By == 0 {
		t.Fatalf("the first engine's lock names no holder: %+v %v", h, err)
	}
	want := fmt.Sprintf("skein-engine: another skein-engine runs for this user: process %d has held %s since ", h.By, held)
	if r.Code != 3 || !strings.HasPrefix(r.Stderr, want) {
		t.Errorf("the second engine: code %d, want 3 and the line %q...:\n%s", r.Code, want, r.Out())
	}
	if code, u := up(t, addr); code != http.StatusOK || u.Contract != spec.DoorVersion {
		t.Errorf("the first, after the second was refused: %d %+v", code, u)
	}
}

// An engine whose program is replaced, as an upgrade puts a new
// skein-engine where it was, or a new skein beside it, ends at its next
// matching of its loops to the fleets, with 4 and the line that
// names the file, not 0: its login unit starts it again only after a
// failure, and so starts the new one.
// While the file is not there, as between an install's remove and its
// write, it goes on answering.
//
// What it costs when this fails: after an upgrade the Engine and every
// fleet's loop run the old build until the machine restarts.
func TestAnEngineWhoseProgramIsReplacedEnds(t *testing.T) { //nolint:paralleltest // serial: it puts new files in the place of the built program and of the skein beside it, which every other test runs
	standIn.Do(func() {
		fake.Program(t, filepath.Dir(program.Path()), standInName(), fake.When("*ends-at-once*"), fake.Sleep(10*time.Minute))
	})
	for _, path := range []string{program.Path(), beside(program.Path())} {
		b, _ := built(t)
		p, addr := listening(t, b)
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// Moved aside, not removed: a file system may give a removed
		// file's number to the next one, which then reads as the same
		// file written again.
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		// Three of its checks while the file is gone, the engine asked
		// whether it is up all the while.
		for window, ask := time.After(3*programAgain), time.Tick(200*time.Millisecond); ; {
			if code, _ := up(t, addr); code != http.StatusOK {
				t.Fatalf("%s not there for a moment: the engine answers %d, want it up", path, code)
			}
			select {
			case <-ask:
				continue
			case <-window:
			}
			break
		}
		next := path + ".new"
		if err := os.WriteFile(next, body, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(next, path); err != nil {
			t.Fatal(err)
		}
		r := p.Wait()
		if r.Code != replaced() || !strings.Contains(r.Stderr, "skein-engine: a program it runs was replaced: "+path+" was replaced at ") ||
			!strings.Contains(r.Stderr, "it ends, and its login unit starts the new one") {
			t.Errorf("%s replaced: code %d, want %d and its line:\n%s", path, r.Code, replaced(), r.Out())
		}
	}
}
