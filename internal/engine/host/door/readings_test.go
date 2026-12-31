package door

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func readingsAt(now *time.Time) *readings {
	return &readings{now: func() time.Time { return *now }, by: map[string]*fleetReading{}}
}

// Ten pages of one fleet read the one reading the worker put: each is told
// the same bytes and the same time, and none of them builds another.
//
// What it costs when this fails: every page rebuilds the fleet's reading, as
// each command does today.
func TestTenPagesCostOneReading(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at.Add(2 * time.Second)
	h := readingsAt(&now)
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{"n":1}`), World: []byte(`{}`)})
	for range 10 {
		got := h.read("acme")
		if got.None || got.Stale || got.Rebuilding || string(got.Report) != `{"n":1}` || !got.At.Equal(at) {
			t.Fatalf("a page read %+v, want the one reading held", got)
		}
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: at.Add(time.Second), Report: []byte(`{"n":2}`)})
	if got := h.read("acme"); string(got.Report) != `{"n":2}` {
		t.Errorf("a put after the reads left %s, want the new reading", got.Report)
	}
}

// A fleet with no reading is None, and a reading older than the limit is
// handed out stale, saying so.
//
// What it costs when this fails: a command takes an empty or an old reading
// for a current one, and shows a fleet under every limit it did not read (R5).
func TestAReadingNoneOrStaleSaysSo(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at
	h := readingsAt(&now)
	if got := h.read("acme"); !got.None || got.Report != nil {
		t.Errorf("a fleet with no reading read %+v, want None and nothing else", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	if got := h.read("acme"); !got.None {
		t.Errorf("a build begun with no reading before it read %+v, want None", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{}`)})
	now = at.Add(spec.ReadingStaleAfter + time.Second)
	if got := h.read("acme"); !got.Stale || got.None {
		t.Errorf("a reading past the limit read %+v, want Stale", got)
	}
}

// A build begun leaves the reading before it as it was, rebuilding; a build
// that failed leaves it too, saying why; a whole one clears both.
//
// What it costs when this fails: a failed build drops the last reading, or
// hides that the one a command reads is not the newest.
func TestABuildBeginningOrFailingKeepsTheReadingBefore(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at
	h := readingsAt(&now)
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{"n":1}`)})
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	if got := h.read("acme"); !got.Rebuilding || string(got.Report) != `{"n":1}` {
		t.Errorf("a build begun read %+v, want the reading before, rebuilding", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", Failed: "the launcher did not answer"})
	if got := h.read("acme"); got.Rebuilding || got.Failed == "" || string(got.Report) != `{"n":1}` {
		t.Errorf("a failed build read %+v, want the reading before and why", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: at.Add(time.Second), Report: []byte(`{"n":2}`)})
	if got := h.read("acme"); got.Failed != "" || got.Rebuilding || string(got.Report) != `{"n":2}` {
		t.Errorf("a whole build read %+v, want the new reading and no failure", got)
	}
}

// A read that finds a stale reading tells of it, once in each stale limit, and
// not while a build is under way; a young reading, none, and no read at all
// tell nothing.
//
// What it costs when this fails: a quiet fleet's second read is read live
// too, or its readers, or its silence, run it round after round.
func TestAStaleReadAsksForOneRound(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at
	h := readingsAt(&now)
	var told []string
	h.stale = func(project string) { told = append(told, project) }
	reads := func(after time.Duration, want int) {
		t.Helper()
		now = at.Add(after)
		h.read("acme")
		if len(told) != want {
			t.Fatalf("after a read at %s: told %v, want %d", after, told, want)
		}
	}
	reads(0, 0) // none yet
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{}`)})
	reads(spec.ReadingStaleAfter, 0)
	stale := spec.ReadingStaleAfter + time.Second
	reads(stale, 1)
	reads(stale+spec.ReadingStaleAfter-time.Second, 1)
	reads(stale+spec.ReadingStaleAfter, 2)
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	reads(stale+3*spec.ReadingStaleAfter, 2)
}

// tellingKeeper is a keeper that takes the word of a stale reading.
type tellingKeeper struct {
	*keeper
	told []string
}

func (k *tellingKeeper) ReadingStale(project string) { k.told = append(k.told, project) }

// A stale read over the socket's route reaches the keeper that takes it.
//
// What it costs when this fails: the reading finds itself stale and no worker
// hears of it.
func TestAStaleReadOfTheRouteReachesTheKeeper(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at.Add(spec.ReadingStaleAfter + time.Second)
	k := &tellingKeeper{keeper: &keeper{}}
	mux := http.NewServeMux()
	readingRoutes(mux, newReadings(k, func() time.Time { return now }))
	v := strconv.Itoa(spec.DoorVersion)
	if code, body := call(t, mux, http.MethodPost, ReadingPutPath, `{"contract":`+v+`,"project":"acme","at":"2026-12-10T16:00:00Z","report":{}}`); code != http.StatusOK {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, body := call(t, mux, http.MethodPost, ReadingReadPath, `{"contract":`+v+`,"project":"acme"}`); code != http.StatusOK {
		t.Fatalf("read: %d %s", code, body)
	}
	if len(k.told) != 1 || k.told[0] != "acme" {
		t.Errorf("told %v, want acme once", k.told)
	}
}
