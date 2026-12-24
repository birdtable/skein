// Package clirun is the build's spec.RunRecords: a run's record is events of
// the machine, which skein-engine keeps with its other events, each sent as
// it happens. One event says the run began, one each change, one how it
// ended, and each holds the run's id.
package clirun

import (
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

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Src is the source of a run's events, and Started, Changed and Ended their
// kinds.
const (
	Src     = "cli"
	Started = "cli.run.started"
	Changed = "cli.run.change"
	Ended   = "cli.run.ended"
)

const (
	// maxData is the most bytes one event's data holds in its row. A longer
	// line is cut, and the event says so.
	maxData = 8 << 10
	// sendWait is how long one send may take: a run waits on its record
	// this long at most, twice.
	sendWait = time.Second
	// keptFolder is where, under skein's state folder, a record the Engine
	// did not take at the run's end waits for the next run that finds the
	// Engine up, and keptMost how many of those one run sends.
	keptFolder = "run-records-unsent"
	keptMost   = 20
)

// Wire makes the events to takes under a state folder the build's run
// records, and returns a function that puts back what was wired before.
func Wire(to func(state string) spec.MachineEvents) func() {
	return spec.RegisterRunRecords(func(state string) (spec.RunRecords, error) {
		if state == "" {
			return nil, errors.New("skein's state folder is not known")
		}
		return records{to: to(state), state: state}, nil
	})
}

type records struct {
	to    spec.MachineEvents
	state string
}

// Begin implements spec.RunRecords. It never fails: a start that was not
// taken is sent again at the end.
func (r records) Begin(argv []string) (spec.RunRecord, error) {
	one := &run{to: r.to, state: r.state, stop: stopsEngine(argv), id: event.NewID(time.Now()), set: map[string]any{}}
	one.now(Started, map[string]any{"argv": argv})
	return one, nil
}

// run is one run's record. held is what was not taken yet: after the first
// send that fails, as one does while `engine start` has no engine to send
// to, the rest waits for Finish.
type run struct {
	to     spec.MachineEvents
	state  string
	stop   bool
	id     string
	set    map[string]any
	held   []spec.SpoolEvent
	failed bool
}

// Change implements spec.RunRecord.
func (r *run) Change(line string) { r.now(Changed, map[string]any{"line": line}) }

// Set implements spec.RunRecord.
func (r *run) Set(field string, v any) { r.set[field] = v }

// Finish implements spec.RunRecord. What the Engine does not take is kept in
// the state folder for the next run that finds the Engine up. A run that
// stopped the Engine itself has nothing to say of it: its Engine is gone by
// the end. Any other run is told its record is behind, and why, and a record
// that could not be kept either gives that error. A send that is taken sends
// the records kept before.
func (r *run) Finish(code int, outcome, summary string) error {
	data := map[string]any{"exit": code, "word": outcome, "what": summary}
	maps.Copy(data, r.set)
	r.hold(Ended, data)
	err := r.send()
	if err != nil {
		if r.state == "" {
			return err
		}
		if kept := r.keep(); kept != nil {
			return errors.Join(err, kept)
		}
		if r.stop {
			return nil
		}
		return fmt.Errorf("the Engine did not take it, so it is kept and the next run with the Engine up sends it: %w", err)
	}
	r.sendKept()
	return nil
}

// stopsEngine is whether argv is `skein engine stop`, flags aside.
func stopsEngine(argv []string) bool {
	var words []string
	for _, a := range names.Unflagged(argv[min(1, len(argv)):]) {
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
		}
	}
	return len(words) >= 2 && words[0]+" "+words[1] == names.EngineStop
}

// keep writes what is held under the state folder, one file a run.
func (r *run) keep() error {
	dir := filepath.Join(r.state, keptFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(r.held)
	if err != nil {
		return err
	}
	return write.File(filepath.Join(dir, r.id+".json"), b, write.Mode(0o600), write.NoSync())
}

// sendKept gives the Engine the records kept by runs that found it down, up
// to keptMost, and removes each one taken. One that can't be read or sent
// stays for the next run.
func (r *run) sendKept() {
	dir := filepath.Join(r.state, keptFolder)
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for i, f := range files {
		if i == keptMost {
			return
		}
		path := filepath.Join(dir, f.Name())
		var held []spec.SpoolEvent
		b, err := os.ReadFile(path) //nolint:gosec // a name read from skein's own folder
		if err != nil || json.Unmarshal(b, &held) != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), sendWait) //nolint:forbidigo // the run's end has no context of its own, and the send has a limit
		err = r.to.PutMachineEvents(ctx, held)
		cancel()
		if err != nil {
			return
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return
		}
	}
}

func (r *run) now(kind string, data map[string]any) {
	r.hold(kind, data)
	if !r.failed {
		r.failed = r.send() != nil
	}
}

func (r *run) hold(kind string, data map[string]any) {
	at := time.Now().UTC()
	data["run"] = r.id
	r.held = append(r.held, spec.SpoolEvent{
		V: event.Version, ID: event.NewID(at), TS: at, Machine: event.LocalMachine(),
		Kind: kind, Src: Src, Data: fit(data),
	})
}

// send gives to what is held, and keeps it where it was not taken: an event
// taken twice is one row.
func (r *run) send() error {
	ctx, cancel := context.WithTimeout(context.Background(), sendWait) //nolint:forbidigo // a change's line is recorded with no context of its own, and the send has a limit
	defer cancel()
	if err := r.to.PutMachineEvents(ctx, r.held); err != nil {
		return err
	}
	r.held = nil
	return nil
}

// fit is data cut until its row holds it, with "cut" set where it was: the
// last of the arguments go first, then the end of a long string.
func fit(data map[string]any) map[string]any {
	for {
		b, err := json.Marshal(data)
		if err != nil || len(b) <= maxData {
			return data
		}
		data["cut"] = true
		// One byte of a string is 6 at most once encoded, so this many off
		// never cuts more than the row asks.
		over := (len(b)-maxData)/6 + 1
		if argv, ok := data["argv"].([]string); ok && len(argv) > 1 {
			data["argv"] = argv[:len(argv)/2]
			continue
		} else if ok && len(argv) == 1 {
			data["argv"] = []string{shorter(argv[0], over)}
			continue
		}
		key, long := "", ""
		for k, v := range data {
			if s, ok := v.(string); ok && len(s) > len(long) {
				key, long = k, s
			}
		}
		if key == "" {
			return data
		}
		data[key] = shorter(long, over)
	}
}

// shorter is s without its last n bytes, whole characters only.
func shorter(s string, n int) string {
	return strings.ToValidUTF8(s[:max(len(s)-n, 0)], "")
}
