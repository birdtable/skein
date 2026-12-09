// Package clirun is the build's spec.RunRecords: a run's record is events of
// the machine, which skein-engine keeps with its other events, each sent as
// it happens. One event says the run began, one each change, one how it
// ended, and each holds the run's id.
package clirun

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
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
)

// Wire makes the events to takes under a state folder the build's run
// records, and returns a function that puts back what was wired before.
func Wire(to func(state string) spec.MachineEvents) func() {
	return spec.RegisterRunRecords(func(state string) (spec.RunRecords, error) {
		if state == "" {
			return nil, errors.New("skein's state folder is not known")
		}
		return records{to(state)}, nil
	})
}

type records struct{ to spec.MachineEvents }

// Begin implements spec.RunRecords. It never fails: a start that was not
// taken is sent again at the end.
func (r records) Begin(argv []string) (spec.RunRecord, error) {
	one := &run{to: r.to, id: event.NewID(time.Now()), set: map[string]any{}}
	one.now(Started, map[string]any{"argv": argv})
	return one, nil
}

// run is one run's record. held is what was not taken yet: after the first
// send that fails, as one does while `engine start` has no engine to send
// to, the rest waits for Finish.
type run struct {
	to     spec.MachineEvents
	id     string
	set    map[string]any
	held   []spec.SpoolEvent
	failed bool
}

// Change implements spec.RunRecord.
func (r *run) Change(line string) { r.now(Changed, map[string]any{"line": line}) }

// Set implements spec.RunRecord.
func (r *run) Set(field string, v any) { r.set[field] = v }

// Finish implements spec.RunRecord, and is why the record is not whole.
func (r *run) Finish(code int, outcome, summary string) error {
	data := map[string]any{"exit": code, "word": outcome, "what": summary}
	maps.Copy(data, r.set)
	r.hold(Ended, data)
	return r.send()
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
