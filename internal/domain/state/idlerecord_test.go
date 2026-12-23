package state

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A live record idle since the last hook event outranks events that still
// read working, and nothing short of that does.
//
// What it costs when this fails: an agent whose turn's end was lost shows as
// working until its next prompt, or one mid turn shows as idle.
func TestARecordIdleSinceTheLastEventOutranksAWorkingHook(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)
	record := func(status string, set time.Time) *spec.SessionRead {
		r := spec.Session{SessionID: "s1", Status: status}
		if !set.IsZero() {
			r.StatusUpdatedAt = set.UnixMilli()
		}
		return &spec.SessionRead{Source: spec.SourceList, Record: r}
	}
	started := &contract.HookReading{Session: "s1", Kind: contract.HookTurnStart, At: at, Turn: contract.HookTurnStart, TurnAt: at}
	tooled := *started
	tooled.Tool = at.Add(2 * time.Minute)
	background := &contract.HookReading{Session: "s1", Kind: contract.HookTurnEnd, At: at, Turn: contract.HookTurnEnd, TurnAt: at, Background: 1, Asked: at.Add(time.Minute)}
	other := *started
	other.Session = "s2"

	later := at.Add(time.Minute)
	idle := contract.Derived{State: contract.Idle, Source: spec.SourceList}
	working := contract.Derived{State: contract.Working, Source: contract.SourceHook}
	for name, c := range map[string]struct {
		read *spec.SessionRead
		hook *contract.HookReading
		want contract.State
		from contract.Derived
	}{
		"idle since":               {read: record(spec.StatusIdle, later), hook: started, from: idle},
		"idle before":              {read: record(spec.StatusIdle, at.Add(-time.Minute)), hook: started, from: working},
		"idle at its moment":       {read: record(spec.StatusIdle, at), hook: started, from: working},
		"idle, a tool after":       {read: record(spec.StatusIdle, later), hook: &tooled, from: working},
		"idle, undated":            {read: record(spec.StatusIdle, time.Time{}), hook: started, from: working},
		"busy since":               {read: record(spec.StatusBusy, later), hook: started, from: working},
		"waiting since":            {read: record(spec.StatusWaiting, later), hook: started, from: working},
		"background tasks running": {read: record(spec.StatusIdle, later), hook: background, want: contract.Working},
		"another session's events": {read: record(spec.StatusBusy, later), hook: &other, from: contract.Derived{State: contract.Working, Source: spec.SourceList}},
	} {
		got := Derive(Facts{Record: c.read, Alive: spec.Yes, Hook: c.hook})
		if c.want != "" {
			if got.State != c.want || got.Source != contract.SourceHook || got.Note == "" {
				t.Errorf("%s: %+v, want the hooks' %s with its note", name, got, c.want)
			}
			continue
		}
		if got != c.from {
			t.Errorf("%s: %+v, want %+v", name, got, c.from)
		}
	}
	unread := &spec.SessionRead{Source: spec.SourceList, Err: errors.New("torn"), Record: record(spec.StatusIdle, later).Record}
	if got := Derive(Facts{Record: unread, Alive: spec.Yes, Hook: started}); got.State != contract.Unknown {
		t.Errorf("an unread record: %+v, want unknown", got)
	}
}
