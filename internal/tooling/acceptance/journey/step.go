package journey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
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

	code   *int
	says   []string
	never  []string
	ledger []string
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

// Event sends e as the binary's hook sends one, at the binary's now
// (j.now, the machine's time, which the binary reads too): a row in the
// journey's Engine, which is where the binary reads events. A runtime's
// hook event, as Claude sends it. Each Advance after it makes it older by
// as much.
func Event(e event.Event) Step {
	return Step{name: "event " + e.Kind + " for " + e.Agent, write: func(j *Journey) error {
		e.V, e.TS = event.Version, j.now().UTC().Truncate(time.Second) // a whole second, as the Engine keeps it
		e.ID = event.NewID(e.TS)
		j.events = append(j.events, e)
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

// step plays s and checks what it left.
func (j *Journey) step(s Step) error {
	j.t.Helper()
	if s.advance > 0 {
		j.Clock = j.Clock.Add(s.advance)
		if err := j.age(s.advance); err != nil {
			return err
		}
	}
	kept := len(j.Ledger()) // past the Advance, which records the ledger again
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
	errs = append(errs, holds("ledger", strings.Split(strings.TrimSpace(j.Ledger()[kept:]), "\n"), s.ledger)...)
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

// age makes every event and file the journey wrote d older: the binary
// reads the machine's own time, so the day moves by moving what it wrote
// back. What the binary wrote itself, its ledger and its records, keeps the
// time it was written at.
func (j *Journey) age(d time.Duration) error {
	for i := range j.events {
		j.events[i].TS = j.events[i].TS.Add(-d)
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
func (j *Journey) put(e event.Event) error {
	ctx, cancel := context.WithTimeout(j.t.Context(), 30*time.Second)
	defer cancel()
	return engineclient.AtSocket(j.State()).PutEvent(ctx, e, nil)
}

// again is the Engine's rows aged as age aged the events: an Engine never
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
	for _, e := range j.events {
		db, err := d.FleetDatabase(e.Project)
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
	for _, e := range j.events {
		if err := j.put(e); err != nil {
			return err
		}
	}
	return nil
}

// record writes ledger's lines, as the Engine read them, to the journey's
// fleet again: each without its place on the chain, which the emptied
// database gives it anew. That database starts with skein-database's own line
// that this Engine may write, so the lines it wrote for the Engines before are
// left out, and the chain's hashes are not the old ones. It fails where the
// ledger's other lines then read other than they did.
func (j *Journey) record(ledger string) error {
	ctx, cancel := context.WithTimeout(j.t.Context(), 30*time.Second)
	defer cancel()
	was, err := unchained(ledger)
	if err != nil {
		return err
	}
	c := engineclient.AtSocket(j.State())
	for _, l := range was {
		if err := c.RecordLine(ctx, Project, []byte(l)); err != nil {
			return fmt.Errorf("record the ledger again: %w", err)
		}
	}
	is, err := unchained(j.Ledger())
	if err != nil {
		return err
	}
	if !slices.Equal(is, was) {
		return fmt.Errorf("the ledger recorded again reads otherwise:\nwas:\n%s\nis:\n%s", strings.Join(was, "\n"), strings.Join(is, "\n"))
	}
	return nil
}

// unchained is ledger's lines, each without its place on the chain, and
// without skein-database's lines of who may write.
func unchained(ledger string) ([]string, error) {
	var out []string
	for l := range strings.Lines(ledger) {
		members := map[string]json.RawMessage{}
		if err := json.Unmarshal([]byte(l), &members); err != nil {
			return nil, fmt.Errorf("a ledger line the Engine sent: %w: %s", err, l)
		}
		if string(members["action"]) == `"`+spec.LedgerWriteGranted+`"` {
			continue
		}
		for _, k := range []string{"seq", "payload_digest", "prev_hash", "hash"} {
			delete(members, k)
		}
		line, err := json.Marshal(members)
		if err != nil {
			return nil, err
		}
		out = append(out, string(line))
	}
	return out, nil
}
