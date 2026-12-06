package index

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// childEnv names what the test binary does when it runs as a child:
// "crash <dir> <file>" or "write <dir> <files> <seed>".
const childEnv = "SKEIN_TEST_INDEX_CHILD"

// The writers' files, lineLen-byte lines, lines of them each, and the
// rounds each writer commits. Eight writers' 4 rounds of up to 3 lines
// over 4 files of 12 ask for about the 48 lines there are, so every file
// is written by several writers at once: more prove nothing more.
const (
	nFiles  = 4
	lines   = 12
	lineLen = 100
	rounds  = 4
)

func child(spec string) int {
	f := strings.Fields(spec)
	x, err := Open(ctx, f[1], opts())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 4
	}
	defer x.Close()
	switch f[0] {
	case "crash":
		path := f[2]
		id, err := identifyPath(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 4
		}
		_, err = x.Round(ctx, Budget{}, func(tx Tx) error {
			if err := tx.Advance(id, path, Position{}, id.Size, []byte("state"), session("crash", 20, t0)); err != nil {
				return err
			}
			fmt.Println("advanced") // the parent kills this process now, the transaction open
			time.Sleep(time.Minute)
			return nil
		})
		fmt.Fprintln(os.Stderr, "not killed:", err)
		return 4
	case "write":
		seed, _ := strconv.ParseUint(f[3], 10, 64)
		r := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // a test's schedule, not a secret
		// every writer opens first, then all start at once: the parent's go
		fmt.Println("ready")
		if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
			fmt.Fprintln(os.Stderr, "no go:", err)
			return 4
		}
		// a round that meets another's lock is tried again: each writer
		// commits its rounds, so every one of the eight writes
		locked, busy := 0, 0
		for done := 0; done < rounds; {
			i, n := r.IntN(nFiles), r.IntN(3)+1
			err := step(x, f[2], i, n)
			if h := x.Health(); h.Busy > busy { // what met the busy, as it met it
				busy = h.Busy
				busyStack(os.Stderr, err)
			}
			switch {
			case errors.Is(err, ErrLocked):
				if locked++; locked > 10_000 {
					fmt.Fprintln(os.Stderr, "never took the lock")
					return 4
				}
				time.Sleep(time.Millisecond)
			case err != nil:
				fmt.Fprintln(os.Stderr, err)
				return 4
			default:
				done++
			}
		}
		// what met the flock, not SQLite's own busy wait, which is Busy
		fmt.Printf("committed %d, locked %d\n", rounds, x.Health().Locked)
		if h := x.Health(); h.Busy > 0 {
			fmt.Fprintf(os.Stderr, "SQLITE_BUSY surfaced: %+v\n", h)
			return 3
		}
		return 0
	}
	return 2
}

func identifyPath(path string) (FileID, error) {
	f, err := os.Open(path) //nolint:gosec // the test's own
	if err != nil {
		return FileID{}, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return FileID{}, err
	}
	return Identify(f, fi)
}

// busyStack writes the error a step met SQLITE_BUSY with, which names the
// call, and every goroutine's stack: a t.Errorf in the parent prints
// none, even under GOTRACEBACK=all.
func busyStack(w io.Writer, err error) {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	fmt.Fprintf(w, "SQLITE_BUSY at %v; every goroutine:\n%s\n", err, buf)
}

// step is one round advancing file i of folder by up to n lines, from where
// the index says it stopped. Its error says which call failed, the read of
// where it stopped or the round.
func step(x *Index, folder string, i, n int) error {
	path := filepath.Join(folder, fmt.Sprintf("f%02d.jsonl", i))
	id, err := identifyPath(path)
	if err != nil {
		return err
	}
	pos, ok, err := x.Read().Resume(ctx, id)
	if err != nil {
		return fmt.Errorf("resume: %w", err)
	}
	from := int64(0)
	if ok {
		from = pos.Offset
	}
	to := min(from+int64(n*lineLen), id.Size)
	_, err = x.Round(ctx, Budget{}, func(tx Tx) error {
		err := tx.Advance(id, path, pos, to, []byte(strconv.FormatInt(to, 10)), linesOf(i, from, to))
		if errors.Is(err, ErrRaced) {
			return nil
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("round: %w", err)
	}
	return nil
}

// atEnd is whether the index holds file i to its end.
func atEnd(x *Index, folder string, i int) (bool, error) {
	id, err := identifyPath(filepath.Join(folder, fmt.Sprintf("f%02d.jsonl", i)))
	if err != nil {
		return false, err
	}
	pos, ok, err := x.Read().Resume(ctx, id)
	return ok && pos.Offset == id.Size, err
}

// linesOf are the facts file i holds between two offsets: a call and its
// tool call per line, and the prompt on the first.
func linesOf(i int, from, to int64) fact.Facts {
	s := fmt.Sprintf("s%02d", i)
	at := t0.Add(time.Duration(i) * time.Hour)
	f := fact.Facts{Sessions: []fact.Session{{ID: s, Kind: fact.Main, Project: "/work/acme", Agent: "hub", StartedAt: at}}}
	for off := from; off < to; off += lineLen {
		k := off / lineLen
		if k == 0 {
			f.Prompts = append(f.Prompts, fact.Prompt{ID: s + "-p", Session: s, Origin: "human", At: at})
		}
		c := fmt.Sprintf("%s-c%d", s, k)
		ts := at.Add(time.Duration(k) * 7 * time.Second)
		f.Calls = append(f.Calls, fact.Call{ID: c, Session: s, Prompt: s + "-p", Seq: k + 1, At: ts, Model: "claude-x", In: k, Out: 2 * k, Offset: off})
		f.Actions = append(f.Actions, fact.Action{ID: c + "-a", Call: c, Session: s, At: ts, Tool: "Bash", OK: yes(), Offset: off + 1})
	}
	return f
}

// writers' files, written once.
func writersFiles(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	for i := range nFiles {
		var b strings.Builder
		for k := range lines {
			fmt.Fprintf(&b, "%-*s\n", lineLen-1, fmt.Sprintf(`{"file":%d,"line":%d}`, i, k))
		}
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("f%02d.jsonl", i)), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

// digest is every row the index holds, but when it read them.
func digest(t *testing.T, dir string) string {
	t.Helper()
	db := raw(t, dir)
	h := sha256.New()
	for _, q := range []string{
		`SELECT dev, ino, "offset", size, head_len, hex(head_sum), gone_at IS NULL FROM sources ORDER BY dev, ino`,
		`SELECT s.ino, k.format, hex(k.state) FROM checkpoints k JOIN sources s ON s.id = k.source_id ORDER BY s.ino`,
		`SELECT id, machine, kind, project, agent, started_at FROM sessions ORDER BY id`,
		`SELECT id, session_id, at, origin FROM prompts ORDER BY id`,
		`SELECT id, session_id, seq, prompt_id, at, tokens_in, tokens_out, at_offset FROM calls ORDER BY id`,
		`SELECT id, call_id, at, tool, ok, at_offset FROM actions ORDER BY id`,
		`SELECT * FROM minutes ORDER BY session_id, minute_at, model`,
	} {
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			v := make([]any, len(cols))
			p := make([]any, len(cols))
			for i := range v {
				p[i] = &v[i]
			}
			if err := rows.Scan(p...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(h, v...)
		}
		_ = rows.Close()
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Eight processes writing at once on the same files leave the
// same rows as one process, keep apart through the flock, and no
// SQLITE_BUSY surfaces. Each writer opens the index and says so, and none
// starts until all have, so they overlap by construction and not by how
// many rounds they run: 4 rounds each, committed, on 4 files of 12 lines
// are enough, where 50 rounds on 20 files of 30 took 21.7 s under race.
// Without the flock no writer meets another's, and the test
// says so. The children are this test binary run again; no session is
// started.
//
// What it costs when this fails: the view, the watch and a status running
// at once lose facts, count them twice, or fail with a busy database.
func TestEightProcessesLeaveTheRowsOneDoes(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs eight processes")
	}
	folder := writersFiles(t)
	many := t.TempDir()
	open(t, many).Close()
	locked := writeAtOnce(t, many, folder)
	// the eight wrote at once, and the flock, not SQLite's busy wait, kept
	// them apart: a writer that never met another's flock proves neither
	if locked == 0 {
		t.Errorf("the writers committed %d rounds and none met another's flock: they did not write at once, or not through it", 8*rounds)
	}
	t.Logf("the writers committed %d rounds and met another's flock %d times", 8*rounds, locked)
	// then one process takes every file to its end: a step of lines reads
	// a whole file, so each file takes one, and a round with nothing left
	// to read is never run (580 of them were 127 s under -race)
	x := open(t, many)
	for i := range nFiles {
		for range lines {
			done, err := atEnd(x, folder, i)
			if err != nil {
				t.Fatal(err)
			}
			if done {
				break
			}
			if err := step(x, folder, i, lines); err != nil {
				t.Fatal(err)
			}
		}
		if done, err := atEnd(x, folder, i); err != nil || !done {
			t.Fatalf("file %d not read to its end: %v", i, err)
		}
	}
	x.Close()

	one := t.TempDir()
	y := open(t, one)
	for i := range nFiles {
		if err := step(y, folder, i, lines); err != nil {
			t.Fatal(err)
		}
	}
	y.Close()
	if a, b := digest(t, many), digest(t, one); a != b {
		t.Errorf("eight processes left other rows than one")
	}
	if n := count(t, raw(t, many), "SELECT count(*) FROM calls"); n != nFiles*lines {
		t.Errorf("%d calls, want %d", n, nFiles*lines)
	}
}

// A writer is one child writing the index, by its pipes.
type writer struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr bytes.Buffer
}

// writeAtOnce runs eight writers on the index in many over folder's files:
// it starts them, waits until each has opened the index and said ready,
// tells them all to go, and is how many times they met another's flock.
func writeAtOnce(t *testing.T, many, folder string) int {
	t.Helper()
	ws := make([]*writer, 8)
	for c := range ws {
		ws[c] = startWriter(t, many, folder, c+1)
	}
	for c, w := range ws {
		if line, err := w.out.ReadString('\n'); err != nil || line != "ready\n" {
			t.Fatalf("writer %d said %q, %v: %s", c, line, err, w.stderr.String())
		}
	}
	for _, w := range ws { // go, all at once
		_, _ = io.WriteString(w.in, "go\n")
		_ = w.in.Close()
	}
	locked := 0
	for c, w := range ws {
		line, _ := w.out.ReadString('\n')
		if err := w.cmd.Wait(); err != nil {
			t.Errorf("writer %d: %v: %s", c, err, w.stderr.String())
			continue
		}
		var done, n int
		if _, err := fmt.Sscanf(line, "committed %d, locked %d", &done, &n); err != nil || done != rounds {
			t.Errorf("writer %d said %q, want %d rounds committed", c, line, rounds)
		}
		locked += n
	}
	return locked
}

// startWriter starts the child that writes with seed, its pipes open.
func startWriter(t *testing.T, many, folder string, seed int) *writer {
	t.Helper()
	w := &writer{cmd: exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")} //nolint:gosec // this test binary
	w.cmd.Env = append(testkit.Clean(os.Environ()), fmt.Sprintf("%s=write %s %s %d", childEnv, many, folder, seed))
	w.cmd.Stderr = &w.stderr
	in, err := w.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.in, w.out = in, bufio.NewReader(out)
	return w
}

// A process killed between Advance and its commit leaves every
// offset and fact as it was, and the file whole.
//
// What it costs when this fails: a crash or a SIGKILL mid-round leaves an
// offset past facts that were never written, and they are never read.
func TestAKillBetweenAdvanceAndCommitLeavesEverythingAsItWas(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open(t, dir).Close()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 2500)))
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$") //nolint:gosec // this test binary
	cmd.Env = append(testkit.Clean(os.Environ()), fmt.Sprintf("%s=crash %s %s", childEnv, dir, path))
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || line != "advanced\n" {
		t.Fatalf("the child said %q, %v", line, err)
	}
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	x := open(t, dir)
	if _, ok := resume(t, x, id); ok {
		t.Error("the killed round's offset was kept")
	}
	db := raw(t, dir)
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Errorf("integrity_check: %q, %v", check, err)
	}
	for _, q := range []string{"SELECT count(*) FROM sources", "SELECT count(*) FROM calls", "SELECT count(*) FROM minutes"} {
		if n := count(t, db, q); n != 0 {
			t.Errorf("%s: %d", q, n)
		}
	}
	advance(t, x, id, path, Position{}, id.Size, nil, session("crash", 20, t0))
	if n := count(t, db, "SELECT count(*) FROM calls"); n != 20 {
		t.Errorf("after the kill, a round wrote %d calls", n)
	}
}
