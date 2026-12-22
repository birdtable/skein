package door

// The reading each fleet's worker last built: POST ReadingPutPath keeps one
// (or notes that a build began, or failed), POST ReadingReadPath hands out the
// last whole one with its age. They are held in the Engine's memory and never
// in a table, need no owned fleet and open no database; an Engine that
// restarts holds none until its workers put again, which a read says (None).
// A read that finds one stale says so to the stream (spec.MovedReading), so
// the fleet's worker builds the next: a quiet fleet has no other event, and
// nothing is built while nobody reads.

import (
	"net/http"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The readings' paths.
const (
	ReadingPutPath  = spec.EngineReadingPutPath
	ReadingReadPath = spec.EngineReadingReadPath
)

// maxReading is the most a put may carry: a fleet's report and world.
const maxReading = 16 << 20

// A staleTeller takes the word that a read found a fleet's reading stale.
type staleTeller interface {
	ReadingStale(project string)
}

// readings is what the Engine holds of each fleet's reading.
type readings struct {
	now func() time.Time
	// stale, where set, is told of a fleet whose reading a read found stale,
	// at most once in each spec.ReadingStaleAfter.
	stale func(project string)
	mu    sync.Mutex
	by    map[string]*fleetReading
}

// fleetReading is one fleet's last whole reading, and whether the next is building.
type fleetReading struct {
	at         time.Time
	report     []byte
	world      []byte
	rebuilding bool
	failed     string
	asked      time.Time // when stale was last told of this reading
}

// put is m taken in: a build begun leaves the reading as it was, rebuilding;
// a failed one leaves it as it was, saying why; a whole one replaces it.
func (h *readings) put(m spec.EngineReadingPut) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.by[m.Project]
	if k == nil {
		k = &fleetReading{}
		h.by[m.Project] = k
	}
	switch {
	case m.Building:
		k.rebuilding = true
	case m.Failed != "":
		k.rebuilding, k.failed = false, m.Failed
	default:
		*k = fleetReading{at: m.At, report: m.Report, world: m.World}
	}
}

// read is project's reading as it is now: None where the Engine holds no
// whole one, whatever it was told of builds begun or failed since. A stale one
// no build is under way for is told to h.stale.
func (h *readings) read(project string) spec.EngineReading {
	out, ask := h.take(project)
	if ask && h.stale != nil {
		h.stale(project) // outside mu: the stream has a lock of its own
	}
	return out
}

// take is read's answer, and whether h.stale is to be told of it.
func (h *readings) take(project string) (spec.EngineReading, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := spec.EngineReading{Contract: spec.DoorVersion}
	k := h.by[project]
	if k == nil || k.report == nil {
		out.None = true
		return out, false
	}
	out.At, out.Report, out.World, out.Rebuilding, out.Failed = k.at, k.report, k.world, k.rebuilding, k.failed
	now := h.now()
	out.Stale = now.Sub(k.at) > spec.ReadingStaleAfter
	ask := out.Stale && !k.rebuilding && now.Sub(k.asked) >= spec.ReadingStaleAfter
	if ask {
		k.asked = now
	}
	return out, ask
}

// readingRoutes adds the readings' put and read to mux, its clock now, a stale
// read told to k where it takes that (staleTeller).
func readingRoutes(mux *http.ServeMux, k Keeper, now func() time.Time) {
	h := &readings{now: now, by: map[string]*fleetReading{}}
	if t, ok := k.(staleTeller); ok {
		h.stale = t.ReadingStale
	}
	mux.HandleFunc("POST "+ReadingPutPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineReadingPut
		if !readUpTo(w, r, maxReading, &m, &m.Contract) {
			return
		}
		h.put(m)
		answer(w, http.StatusOK, struct{}{})
	})
	mux.HandleFunc("POST "+ReadingReadPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineLaunchAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		answer(w, http.StatusOK, h.read(m.Project))
	})
}
