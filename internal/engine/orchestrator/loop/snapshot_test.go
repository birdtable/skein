package loop

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// filled is a value of t with every field it can hold set, so a field a
// kept world drops shows: funcs and interfaces are left nil.
func filled(t reflect.Type, depth int) reflect.Value {
	v := reflect.New(t).Elem()
	switch {
	case t == reflect.TypeFor[time.Time]():
		v.Set(reflect.ValueOf(time.Unix(1_800_000_000+int64(depth), 0).UTC()))
	case t == reflect.TypeFor[json.RawMessage]():
		v.Set(reflect.ValueOf(json.RawMessage(`{"k":1}`)))
	case depth > 6:
	default:
		switch t.Kind() {
		case reflect.Bool:
			v.SetBool(true)
		case reflect.String:
			v.SetString("s")
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			v.SetInt(int64(depth + 1))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			v.SetUint(uint64(depth + 1))
		case reflect.Float32, reflect.Float64:
			v.SetFloat(1.5)
		case reflect.Pointer:
			v.Set(filled(t.Elem(), depth+1).Addr())
		case reflect.Slice:
			v.Set(reflect.Append(reflect.MakeSlice(t, 0, 1), filled(t.Elem(), depth+1)))
		case reflect.Map:
			v.Set(reflect.MakeMap(t))
			v.SetMapIndex(filled(t.Key(), depth+1), filled(t.Elem(), depth+1))
		case reflect.Struct:
			for i := range t.NumField() {
				if t.Field(i).IsExported() {
					v.Field(i).Set(filled(t.Field(i).Type, depth+1))
				}
			}
		}
	}
	return v
}

// unfunc is o without its funcs, which a kept world sets again on reading.
func unfunc(o plan.Observed) plan.Observed {
	o.InHome, o.BoundSize = nil, nil
	return o
}

// A world kept by a round is the world it read: every field of what each
// agent was observed to be, of the fleet's counts and of each session read
// comes back, an error as its words.
//
// What it costs when this fails: a command plans from a world missing a
// field the round read (a holder, a stand-down, an unread reason), so it
// starts what the round would have held (R4) or reads idle what was
// unread (R5).
func TestAKeptWorldIsTheWorldTheRoundRead(t *testing.T) {
	t.Parallel()
	o := filled(reflect.TypeFor[plan.Observed](), 0).Interface().(plan.Observed)       //nolint:forcetypeassert // filled makes a value of the type
	fleet := filled(reflect.TypeFor[contract.Fleet](), 0).Interface().(contract.Fleet) //nolint:forcetypeassert // as above
	fleet.Unread, fleet.MachineUnread, fleet.Reserved = "", "", 0
	r := filled(reflect.TypeFor[spec.SessionRead](), 0).Interface().(spec.SessionRead) //nolint:forcetypeassert // as above
	r.Err = errors.New("the record is torn")
	at := time.Unix(1_800_000_000, 0).UTC()
	c := &Crew{World: plan.World{Observed: map[string]plan.Observed{"builder-2": o}, Fleet: fleet, Boot: at}, Reads: []spec.SessionRead{r}}
	c.Roster, c.Now, c.Mark = &formation.Formation{Project: "acme"}, func() time.Time { return at }, plan.MarkNow(ledgerOf(3))
	c.ReadAt = at // as Read leaves it
	c.Dirs = paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	c.listed = Listing{Agents: []Seen{{Name: "builder-2", Session: "0f1e2d3c"}}}
	c.Agents = []plan.Agent{{Name: "builder-2"}}
	asked := filled(reflect.TypeFor[KeptAsks](), 0).Interface().(KeptAsks) //nolint:forcetypeassert // as above
	c.log = &KeptLog{Agents: map[string]KeptAsks{"builder-2": asked, "gone": {}}, Queued: map[string]time.Time{"builder-2": at}}
	c.keepWorld()
	got, err := Kept(c.Dirs, "acme")
	if err != nil {
		t.Fatalf("a world read whole was not kept: %v", err)
	}
	if entries, _ := os.ReadDir(c.Dirs.State); len(entries) != 0 {
		t.Errorf("the state folder holds %v: a kept world belongs in skein's cache", entries)
	}
	if got.Sessions["builder-2"] != "0f1e2d3c" {
		t.Errorf("the sessions kept as %v, want builder-2's", got.Sessions)
	}
	if !reflect.DeepEqual(unfunc(got.Observed["builder-2"]), unfunc(o)) {
		t.Errorf("builder-2 kept as\n%+v\nwant\n%+v", got.Observed["builder-2"], o)
	}
	if !reflect.DeepEqual(got.Fleet, fleet) || !got.At.Equal(at) || got.Lines != 3 || !got.Boot.Equal(at) {
		t.Errorf("the fleet kept as %+v at %s after %d lines, want %+v at %s after 3", got.Fleet, got.At, got.Lines, fleet, at)
	}
	if want := (&KeptLog{Agents: map[string]KeptAsks{"builder-2": asked}, Queued: map[string]time.Time{"builder-2": at}}); !reflect.DeepEqual(got.Log, want) {
		t.Errorf("the ledger's answers kept as\n%+v\nwant builder-2's\n%+v", got.Log, want)
	}
	if len(got.Reads) != 1 || got.Reads[0].Err != "the record is torn" {
		t.Fatalf("the session reads kept as %+v, want one with its error's words", got.Reads)
	}
	back := got.Reads[0].SessionRead
	back.Err, r.Err = nil, nil
	if !reflect.DeepEqual(back, r) {
		t.Errorf("the session read kept as\n%+v\nwant\n%+v", back, r)
	}
}

// A world whose read left anything unread is never kept, and a kept one is
// not taken when it is older than young, from a clock ahead of the
// command's, or when the ledger moved since: a command reads live then.
//
// What it costs when this fails: a command plans from a world that was
// never read whole (R5), or from one a start or stop since has changed, and
// starts an agent twice or one a person stopped.
func TestAKeptWorldIsTakenOnlyYoungWholeAndBeforeTheLedgerMoves(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0).UTC()
	for name, w := range map[string]plan.World{
		"unread":         {Unread: "the launcher could not list what it holds"},
		"no list":        {NoList: "claude agents --json timed out"},
		"no ledger":      {NoLedger: "the Engine did not answer"},
		"fleet unread":   {Fleet: contract.Fleet{Unread: "x"}},
		"machine unread": {Fleet: contract.Fleet{MachineUnread: "x"}},
	} {
		c := &Crew{World: w, Roster: &formation.Formation{}}
		if _, ok := c.Snapshot(at, plan.MarkNow(ledgerOf(1))); ok {
			t.Errorf("a world read with %s was kept", name)
		}
		if c.NotWhole(plan.MarkNow(ledgerOf(1))) == "" {
			t.Errorf("a world read with %s says nothing was left unread", name)
		}
	}
	part := &Crew{Roster: &formation.Formation{}, listed: Listing{Partial: "the agents' contexts: request body too large"}}
	if _, ok := part.Snapshot(at, plan.MarkNow(ledgerOf(1))); ok || !strings.Contains(part.NotWhole(plan.MarkNow(ledgerOf(1))), "the agents' contexts") {
		t.Errorf("a listing read in part: kept %v, said %q; want it not kept and what was unread said", ok, part.NotWhole(plan.MarkNow(ledgerOf(1))))
	}
	if got := PartOf("the hook events", []string{"the agents' contexts"}); got != "the hook events; the agents' contexts" {
		t.Errorf("a listing read in two parts says %q", got)
	}
	if got := PartOf("", nil); got != "" {
		t.Errorf("a whole listing says %q was read in part", got)
	}
	if why := (&Crew{Roster: &formation.Formation{}}).NotWhole(plan.MarkNow(ledgerOf(1))); why != "" {
		t.Errorf("a whole read says %q was left unread", why)
	}
	if _, ok := (&Crew{Roster: &formation.Formation{}}).Snapshot(at, plan.MarkNow(func(int) ([]spec.LedgerLine, int, int, error) { return nil, 0, 0, errors.New("down") })); ok {
		t.Error("a world kept by a ledger that was not read was kept")
	}
	c := &Crew{Roster: &formation.Formation{Project: "acme"}, Now: func() time.Time { return at }, Mark: plan.MarkNow(ledgerOf(1))}
	c.Dirs = paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	c.keepWorld()
	c.listed.Partial = "the hook events" // the next round read them only in part
	c.keepWorld()
	if _, err := Kept(c.Dirs, "acme"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after a round read in part the world an earlier round kept is still there (%v): a command would plan from it", err)
	}
	s := Snapshot{At: at, Lines: 2, Log: &KeptLog{}}
	young := 15 * time.Second
	if (&Crew{}).ReadFrom(t.Context(), nil, Snapshot{At: at, Lines: 2}, at.Add(time.Second), young, ledgerOf(2)) {
		t.Error("a world was taken that kept no answer of the ledger")
	}
	for name, c := range map[string]struct {
		now    time.Time
		ledger plan.Ledger
	}{
		"older than young":      {at.Add(young + time.Second), ledgerOf(2)},
		"from a later clock":    {at.Add(-time.Second), ledgerOf(2)},
		"after the ledger move": {at.Add(time.Second), ledgerOf(3)},
		"with the ledger down":  {at.Add(time.Second), func(int) ([]spec.LedgerLine, int, int, error) { return nil, 0, 0, errors.New("down") }},
	} {
		if (&Crew{}).ReadFrom(t.Context(), nil, s, c.now, young, c.ledger) {
			t.Errorf("a world was taken %s", name)
		}
	}
}

// ledgerOf is a ledger of n lines, each a start.
func ledgerOf(n int) plan.Ledger {
	return func(after int) ([]spec.LedgerLine, int, int, error) {
		var tail []spec.LedgerLine
		for range max(n-after, 0) {
			tail = append(tail, spec.LedgerLine{Action: "start"})
		}
		return tail, n, 0, nil
	}
}
