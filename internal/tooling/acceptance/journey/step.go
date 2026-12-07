package journey

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A Step is one thing the day does, and what it must leave behind. Build
// one with Cmd, Advance, File or Event, then add what it must leave.
type Step struct {
	name    string
	advance time.Duration
	args    []string
	env     map[string]string
	write   func(j *Journey) error

	code      *int
	says      []string
	never     []string
	ledger    []string
	decisions []string
}

// Cmd runs the binary with args in the project's folder.
func Cmd(args ...string) Step {
	return Step{name: "skein " + strings.Join(args, " "), args: args}
}

// Advance moves the day's clock by d: what a later step writes is d newer.
func Advance(d time.Duration) Step {
	return Step{name: "advance " + d.String(), advance: d}
}

// File writes body to path, under the project's folder when relative. Each
// Advance after it makes it older by as much.
func File(path, body string) Step {
	return Step{name: "write " + path, write: func(j *Journey) error {
		if !filepath.IsAbs(path) {
			path = filepath.Join(j.Dir, path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return err
		}
		j.files = append(j.files, path)
		return nil
	}}
}

// Event writes e as the binary's hook records one, at the binary's now
// (j.now, the machine's time, which the binary reads too): a line in the
// spool and a row in the journey's Engine, which is where the binary reads
// events. A runtime's hook event, as Claude sends it. Each Advance after it
// makes it older by as much.
func Event(e spool.Event) Step {
	return Step{name: "event " + e.Kind + " for " + e.Agent, write: func(j *Journey) error {
		e.V, e.TS = spool.Version, j.now().UTC().Truncate(time.Second) // a whole second, so an aged line keeps its length
		e.ID = spool.NewID(e.TS)
		line, err := spool.Encode(e)
		if err != nil {
			return err
		}
		dir := filepath.Join(j.State(), e.Project, "events")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		path := spool.Day(dir, e.TS)
		if err := appendTo(path, line); err != nil {
			return err
		}
		j.events = append(j.events, written{path: path, event: e, line: line})
		return j.put(e)
	}}
}

// Do runs f as a step named name: whatever else the day does to the
// machine (an edit to the roster init wrote, a pushed worktree).
func Do(name string, f func(j *Journey) error) Step {
	return Step{name: name, write: f}
}

// As runs the step's command with key=value over the journey's Env, for
// this step alone (SKEIN_AGENT, as an agent runs it).
func (s Step) As(key, value string) Step {
	env := maps.Clone(s.env)
	if env == nil {
		env = map[string]string{}
	}
	env[key] = value
	s.env = env
	s.name += " (" + key + "=" + value + ")"
	return s
}

// Exits is the exit code the command must give.
func (s Step) Exits(code int) Step { s.code = &code; return s }

// Says is text the command's output must hold, on either stream.
func (s Step) Says(text ...string) Step { s.says = append(s.says, text...); return s }

// Never is text the command's output must not hold.
func (s Step) Never(text ...string) Step { s.never = append(s.never, text...); return s }

// Ledgers is text the ledger lines the step wrote must hold, each in one line.
func (s Step) Ledgers(text ...string) Step { s.ledger = append(s.ledger, text...); return s }

// Decides is text the guard's decisions the step wrote must hold, each in
// one guard.decision line of the spool.
func (s Step) Decides(text ...string) Step { s.decisions = append(s.decisions, text...); return s }

// step plays s and checks what it left.
func (j *Journey) step(s Step) error {
	j.t.Helper()
	before, kept := j.sizes(), len(j.Ledger())
	if s.advance > 0 {
		j.Clock = j.Clock.Add(s.advance)
		if err := j.age(s.advance); err != nil {
			return err
		}
	}
	if s.write != nil {
		if err := s.write(j); err != nil {
			return err
		}
	}
	var r clitest.Result
	if s.args != nil {
		env := make(map[string]string, len(j.Env)+len(s.env))
		maps.Copy(env, j.Env)
		maps.Copy(env, s.env)
		r = clitest.RunIn(j.t, j.Dir, env, s.args...)
	}
	var errs []error
	if s.code != nil && r.Code != *s.code {
		errs = append(errs, fmt.Errorf("exit %d, want %d", r.Code, *s.code))
	}
	for _, w := range s.says {
		if !strings.Contains(r.Out(), w) {
			errs = append(errs, fmt.Errorf("the output does not say %q", w))
		}
	}
	for _, w := range s.never {
		if strings.Contains(r.Out(), w) {
			errs = append(errs, fmt.Errorf("the output says %q", w))
		}
	}
	added := j.added(before)
	errs = append(errs, holds("ledger", strings.Split(strings.TrimSpace(j.Ledger()[kept:]), "\n"), s.ledger)...)
	errs = append(errs, holds("guard decision", lines(added, `"kind":"`+spool.GuardDecision+`"`), s.decisions)...)
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w\noutput:\n%s", errors.Join(errs...), r.Out())
}

// holds is an error for each text no line holds.
func holds(what string, got []string, want []string) []error {
	var errs []error
	for _, w := range want {
		found := false
		for _, l := range got {
			if strings.Contains(l, w) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Errorf("no %s line the step wrote holds %q:\n%s", what, w, strings.Join(got, "\n")))
		}
	}
	return errs
}

// sizes is the length of every spool file, before a step.
func (j *Journey) sizes() map[string]int64 {
	files, err := filepath.Glob(filepath.Join(j.State(), "*", "events", "*"))
	if err != nil {
		j.t.Fatalf("the spool's files: %v", err) // a pattern of the journey's own: a bad one is a bug here
	}
	at := make(map[string]int64, len(files))
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil {
			at[f] = fi.Size()
		}
	}
	return at
}

// added is what each file gained since before, by file.
func (j *Journey) added(before map[string]int64) map[string]string {
	out := map[string]string{}
	for f := range j.sizes() {
		b, err := os.ReadFile(f) //nolint:gosec // the journey's own state folder
		if err != nil || int64(len(b)) <= before[f] {
			continue
		}
		out[f] = string(b[before[f]:])
	}
	return out
}

// lines is the added lines of every spool file that hold kind.
func lines(added map[string]string, kind string) []string {
	var got []string
	for f, text := range added {
		if filepath.Base(filepath.Dir(f)) != "events" {
			continue
		}
		for l := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
			if l != "" && strings.Contains(l, kind) {
				got = append(got, l)
			}
		}
	}
	return got
}

// written is an event a step wrote: the file, the event and its line.
type written struct {
	path  string
	event spool.Event
	line  []byte
}

// age makes every event and file the journey wrote d older: the binary
// reads the machine's own time, so the day moves by moving what it wrote
// back. An event that ages past midnight moves to its day's file. What the
// binary wrote itself, its ledger and its records, keeps the time it was
// written at.
func (j *Journey) age(d time.Duration) error {
	for i, w := range j.events {
		e := w.event
		e.TS = e.TS.Add(-d)
		line, err := spool.Encode(e)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(w.path)
		if err != nil {
			return err
		}
		if !bytes.Contains(b, w.line) {
			return fmt.Errorf("the event %s is gone from %s", e.ID, w.path)
		}
		path := spool.Day(filepath.Dir(w.path), e.TS)
		if path == w.path {
			b = bytes.Replace(b, w.line, line, 1)
		} else {
			b = bytes.Replace(b, w.line, nil, 1)
			if err := appendTo(path, line); err != nil {
				return err
			}
		}
		if err := os.WriteFile(w.path, b, 0o600); err != nil { //nolint:gosec // a spool file the journey wrote, under its own state folder
			return err
		}
		j.events[i] = written{path: path, event: e, line: line}
	}
	for _, f := range j.files {
		fi, err := os.Stat(f)
		if err != nil {
			return err
		}
		at := fi.ModTime().Add(-d)
		if err := os.Chtimes(f, at, at); err != nil {
			return err
		}
	}
	return j.again()
}

// put gives e to the journey's Engine as a row of its fleet.
func (j *Journey) put(e spool.Event) error {
	ctx, cancel := context.WithTimeout(j.t.Context(), 30*time.Second)
	defer cancel()
	return engineclient.AtSocket(j.State()).PutEvent(ctx, e, nil)
}

// again is the Engine's rows aged as age aged the lines: an Engine never
// changes a row it holds, so it is stopped, the databases of the fleets the
// day's events are of removed, and started again on the same state folder,
// and each event put in again at its age. The fleet's database holds its
// ledger too, so its lines are recorded again first, in order, and read
// back as they were. A day that wrote no event keeps its Engine.
func (j *Journey) again() error {
	if len(j.events) == 0 {
		return nil
	}
	ledger := j.Ledger()
	j.stop()
	d := paths.Dirs{State: j.State()}
	for _, w := range j.events {
		db, err := d.FleetDatabase(w.event.Project)
		if err != nil {
			return err
		}
		for _, f := range []string{db, db + ".wal"} {
			if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	j.stop = enginetest.Again(j.owner, j.Dir, j.Env)
	if err := j.record(ledger); err != nil {
		return err
	}
	for _, w := range j.events {
		if err := j.put(w.event); err != nil {
			return err
		}
	}
	return nil
}

// appendTo appends line to the spool file path.
func appendTo(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the journey's own state folder
	if err != nil {
		return err
	}
	_, err = f.Write(line)
	return errors.Join(err, f.Close())
}

// record writes ledger's lines, as the Engine read them, to the journey's
// fleet again: each without the place on the chain the Engine gives it, so
// it seals each onto the same chain, and fails where the ledger then reads
// other than it did.
func (j *Journey) record(ledger string) error {
	ctx, cancel := context.WithTimeout(j.t.Context(), 30*time.Second)
	defer cancel()
	c := engineclient.AtSocket(j.State())
	for _, l := range strings.Split(strings.TrimSpace(ledger), "\n") {
		if l == "" {
			continue
		}
		members := map[string]json.RawMessage{}
		if err := json.Unmarshal([]byte(l), &members); err != nil {
			return fmt.Errorf("a ledger line the Engine sent: %w: %s", err, l)
		}
		for _, k := range []string{"seq", "payload_digest", "prev_hash", "hash"} {
			delete(members, k)
		}
		line, err := json.Marshal(members)
		if err != nil {
			return err
		}
		if err := c.RecordLine(ctx, Project, line); err != nil {
			return fmt.Errorf("record the ledger again: %w", err)
		}
	}
	if got := j.Ledger(); got != ledger {
		return fmt.Errorf("the ledger recorded again reads otherwise:\nwas:\n%s\nis:\n%s", ledger, got)
	}
	return nil
}
