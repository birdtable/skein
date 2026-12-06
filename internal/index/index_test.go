package index

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A round advances a file's offset together with
// its facts and the parser's state, and Resume gives back where it stopped.
//
// What it costs when this fails: the next process parses again what this
// one already did, or goes on from an offset its facts never reached.
func TestAnAdvanceKeepsTheOffsetTheStateAndTheFacts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 600)))
	if _, ok := resume(t, x, id); ok {
		t.Fatal("a file never read is held")
	}
	w := advance(t, x, id, path, Position{}, 600, []byte("state"), session("s1", 5, t0))
	if len(w.Advanced) != 1 || len(w.Raced) != 0 || w.Bytes != 600 {
		t.Errorf("written: %+v", w)
	}
	p, ok := resume(t, x, id)
	if !ok || p.Offset != 600 || string(p.State) != "state" || p.Format != testFormat || p.HeadLen != 600 {
		t.Errorf("resumed: %v %+v", ok, p)
	}
	db := raw(t, dir)
	for q, want := range map[string]int{
		"SELECT count(*) FROM calls":                                              5,
		"SELECT count(*) FROM actions":                                            5,
		"SELECT count(*) FROM prompts":                                            1,
		"SELECT count(*) FROM sessions WHERE machine = 'box' AND agent = 'hub'":   1,
		"SELECT sum(calls) FROM minutes":                                          5,
		"SELECT count(*) FROM sources WHERE path = '" + path + "' AND size = 600": 1,
	} {
		if got := count(t, db, q); got != want {
			t.Errorf("%s: %d, want %d", q, got, want)
		}
	}
	if h := x.Health(); h.Commits != 1 || h.Failed+h.Locked+h.Busy+h.Raced != 0 {
		t.Errorf("health: %+v", h)
	}
}

// An offset moves only from where it was, and a race fails that
// source alone; the rest of the round commits.
//
// What it costs when this fails: two processes that read one file both
// write its facts from different offsets, or one race throws away a whole
// round's work.
func TestAnOffsetMovesOnlyFromWhereItWasAndARaceFailsOneSource(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	p1, p2 := filepath.Join(t.TempDir(), "a.jsonl"), filepath.Join(t.TempDir(), "b.jsonl")
	a, b := file(t, p1, []byte(strings.Repeat("a", 900))), file(t, p2, []byte(strings.Repeat("b", 900)))
	advance(t, x, a, p1, Position{}, 300, []byte("1"), session("sa", 2, t0))
	stale := Position{} // what a second process resumed before the first committed
	w, err := x.Round(ctx, Budget{}, func(tx Tx) error {
		if err := tx.Advance(a, p1, stale, 900, []byte("2"), session("sa", 8, t0)); !errors.Is(err, ErrRaced) {
			t.Errorf("a stale advance: %v", err)
		}
		return tx.Advance(b, p2, Position{}, 900, []byte("b"), session("sb", 1, t0))
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Raced) != 1 || len(w.Advanced) != 1 {
		t.Errorf("written: %+v", w)
	}
	if p, _ := resume(t, x, a); p.Offset != 300 || string(p.State) != "1" {
		t.Errorf("the raced source moved: %+v", p)
	}
	if p, ok := resume(t, x, b); !ok || p.Offset != 900 {
		t.Errorf("the other source did not commit: %+v", p)
	}
	db := raw(t, dir)
	if n := count(t, db, "SELECT count(*) FROM calls WHERE session_id = 'sa'"); n != 2 {
		t.Errorf("the raced source's facts were kept: %d calls", n)
	}
	if h := x.Health(); h.Raced != 1 {
		t.Errorf("health: %+v", h)
	}
}

// A file first seen empty is keyed by its head as it grows, and
// a file whose head no longer matches is another file under the same inode,
// read from its start.
//
// What it costs when this fails: an empty file's digest matches every file,
// so a transcript written later under a reused inode is read on from the
// first one's offset.
func TestAHeadGrowsFromEmptyAndAnotherHeadIsAnotherFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, nil)
	if id.HeadLen != 0 {
		t.Fatalf("an empty file's head: %d", id.HeadLen)
	}
	advance(t, x, id, path, Position{}, 0, []byte("0"), fact.Facts{})
	id = file(t, path, []byte("first line\n"))
	p, ok := resume(t, x, id)
	if !ok || p.HeadLen != 0 {
		t.Fatalf("a grown file is not the empty one it was: %v %+v", ok, p)
	}
	advance(t, x, id, path, p, 11, []byte("11"), fact.Facts{})
	if p, ok := resume(t, x, id); !ok || p.HeadLen != 11 || p.Offset != 11 {
		t.Fatalf("the head was not refreshed: %v %+v", ok, p)
	}
	// the same inode, rewritten with another first line
	other := file(t, path, []byte("other line\nmore\n"))
	if other.Dev != id.Dev || other.Ino != id.Ino {
		t.Skip("the file system gave the rewrite another inode")
	}
	if _, ok := resume(t, x, other); ok {
		t.Fatal("another file under the inode was resumed from the first one's offset")
	}
	advance(t, x, other, path, Position{}, 16, []byte("16"), fact.Facts{})
	db := raw(t, dir)
	if n := count(t, db, "SELECT count(*) FROM sources WHERE gone_at IS NOT NULL"); n != 1 {
		t.Errorf("the first file was not retired: %d", n)
	}
	if p, ok := resume(t, x, other); !ok || p.Offset != 16 {
		t.Errorf("the second file: %v %+v", ok, p)
	}
}

// A parser's state over its cap is not kept, and the file is
// parsed again from its start next round, its facts replayed harmlessly.
//
// What it costs when this fails: one huge blob rewritten every minute
// through the WAL, for every live session.
func TestAStateOverItsCapIsDroppedAndTheFileReadAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 500)))
	advance(t, x, id, path, Position{}, 500, make([]byte, StateMax+1), session("s1", 3, t0))
	p, ok := resume(t, x, id)
	if ok || p.Offset != 500 || p.State != nil {
		t.Fatalf("a state over the cap was given back: %v %+v", ok, p)
	}
	if h := x.Health(); h.State != 1 {
		t.Errorf("health: %+v", h)
	}
	// parsed again from 0: the same facts, the offset compared where it is
	advance(t, x, id, path, p, 500, make([]byte, StateMax), session("s1", 3, t0))
	if p, ok := resume(t, x, id); !ok || len(p.State) != StateMax {
		t.Errorf("a state at the cap was not kept: %v %d", ok, len(p.State))
	}
	if n := count(t, raw(t, dir), "SELECT sum(calls) FROM minutes"); n != 3 {
		t.Errorf("a replay counted its calls again: %d", n)
	}
}

// minutes is the one rollup table, held equal to minutes_v. A replay
// changes nothing, and a tool call's result that comes a round later moves
// its error count.
//
// What it costs when this fails: the history the view draws from minutes
// says another number than the calls it summarises.
func TestMinutesEqualTheirViewAfterAReplayAndALateResult(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 4000)))
	f := session("s1", 90, t0) // a minute and a half
	f.Actions[10].OK = nil
	f.Compactions = []fact.Compaction{{Session: "s1", At: t0.Add(70 * time.Second), PreTokens: i64(9), Offset: 3500}}
	advance(t, x, id, path, Position{}, 2000, nil, f)
	p, _ := resume(t, x, id)
	late := fact.Facts{Actions: []fact.Action{{ID: f.Actions[10].ID, Call: f.Actions[10].Call, Session: "s1", At: f.Actions[10].At,
		Tool: "Read", OK: no(), EndedAt: f.Actions[10].At.Add(time.Second), Offset: 3900}}}
	advance(t, x, id, path, p, 4000, nil, late)
	p, _ = resume(t, x, id)
	advance(t, x, id, path, p, 4000, nil, f) // a replay of everything
	db := raw(t, dir)
	for _, q := range []string{"SELECT * FROM minutes EXCEPT SELECT * FROM minutes_v", "SELECT * FROM minutes_v EXCEPT SELECT * FROM minutes"} {
		if n := count(t, db, "SELECT count(*) FROM ("+q+")"); n != 0 {
			t.Errorf("%s: %d rows", q, n)
		}
	}
	if n := count(t, db, "SELECT sum(errors) FROM minutes"); n != 1 {
		t.Errorf("errors: %d", n)
	}
	if n := count(t, db, "SELECT sum(calls) FROM minutes"); n != 90 {
		t.Errorf("calls: %d", n)
	}
}

// References across files are deferred. A subagent read before its
// parent, a call whose prompt no file read so far holds, and a prompt whose
// SendMessage is in a file not read yet each commit.
//
// What it costs when this fails: a deferred key that can't be met fails the
// round at its commit, and every round after it, so the index stops.
func TestAReferenceToAFileNotYetReadDoesNotFailTheRound(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	sub := filepath.Join(t.TempDir(), "agent-1.jsonl")
	id := file(t, sub, []byte(strings.Repeat("s", 300)))
	f := fact.Facts{
		Sessions: []fact.Session{{ID: "agent-1", Kind: fact.Subagent, Parent: "parent", StartedAt: t0}},
		Prompts:  []fact.Prompt{{ID: "p2", Session: "agent-1", Origin: "peer", FromAction: "toolu-elsewhere", At: t0}},
		Calls:    []fact.Call{{ID: "c1", Session: "agent-1", Prompt: "p-missing", Seq: 1, At: t0, Model: "claude-x", In: 1}},
	}
	advance(t, x, id, sub, Position{}, 300, nil, f)
	db := raw(t, dir)
	if n := count(t, db, "SELECT count(*) FROM sessions WHERE id = 'parent' AND kind = 'main'"); n != 1 {
		t.Errorf("no stub for the parent: %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM calls WHERE prompt_id IS NULL"); n != 1 {
		t.Errorf("a call kept a prompt no file holds: %d", n)
	}
	// the parent's own file, read later, fills its stub
	par := filepath.Join(t.TempDir(), "parent.jsonl")
	pid := file(t, par, []byte(strings.Repeat("p", 300)))
	pf := session("parent", 1, t0.Add(-time.Minute))
	pf.Actions[0].Tool, pf.Actions[0].Spawned = "Agent", "agent-1"
	advance(t, x, pid, par, Position{}, 300, nil, pf)
	if n := count(t, db, "SELECT count(*) FROM sessions WHERE id = 'parent' AND agent = 'hub' AND started_at = ?", ms(t0.Add(-time.Minute))); n != 1 {
		t.Errorf("the parent's stub was not filled")
	}
	if n := count(t, db, "SELECT count(*) FROM pragma_foreign_key_check"); n != 0 {
		t.Errorf("%d foreign keys unmet", n)
	}
}

// The walk retires what Claude swept, under the folders it walked only,
// read before the walk.
func TestSweepRetiresWhatClaudeSweptUnderTheFoldersWalked(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	home, elsewhere := t.TempDir(), t.TempDir()
	var ids []FileID
	var paths []string
	for _, p := range []string{filepath.Join(home, "a.jsonl"), filepath.Join(home, "b.jsonl"), filepath.Join(elsewhere, "c.jsonl")} {
		ids, paths = append(ids, file(t, p, []byte(p))), append(paths, p)
	}
	if _, err := x.Round(ctx, Budget{}, func(tx Tx) error {
		for i, id := range ids {
			if err := tx.Advance(id, paths[i], Position{}, id.Size, nil, fact.Facts{}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Round(ctx, Budget{}, func(tx Tx) error { return tx.Sweep(ids[:1], []string{home}, t0.Add(time.Second)) }); err != nil {
		t.Fatal(err)
	}
	db := raw(t, dir)
	if n := count(t, db, "SELECT count(*) FROM sources WHERE gone_at IS NOT NULL AND path = ?", paths[1]); n != 1 {
		t.Errorf("the swept file is live")
	}
	if n := count(t, db, "SELECT count(*) FROM sources WHERE gone_at IS NULL"); n != 2 {
		t.Errorf("%d live, want the kept one and the one under another folder", n)
	}
}

// The index's file is its owner's alone, as the state is.
func TestTheIndexIsTheOperatorsAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open(t, dir)
	for _, f := range []string{File, Lock} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", f, fi.Mode().Perm())
		}
	}
}

// The index's folder is under the state folder of the Dirs it is handed,
// whatever the environment says: the run's folders are read once, at its
// start, and handed down (#3455). A zero Dirs is refused, never read again
// from the environment.
//
// What it costs when this fails: a test, or a command given another
// machine's folders, opens the person's own index and writes into it.
func TestDirIsTheRunsStateFolder(t *testing.T) {
	env := t.TempDir()
	t.Setenv("XDG_STATE_HOME", env)
	t.Setenv("HOME", env)
	state := filepath.Join(t.TempDir(), "skein")
	dir, err := Dir(paths.Dirs{State: state})
	if err != nil || dir != filepath.Join(state, "index") {
		t.Errorf("Dir of a run's folders = %q, %v; want %q", dir, err, filepath.Join(state, "index"))
	}
	if dir, err := Dir(paths.Dirs{}); err == nil {
		t.Errorf("Dir of no folders = %q, read from the environment; want it refused", dir)
	}
}
