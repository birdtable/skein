package door

// The reading each fleet's worker last built: POST ReadingPutPath keeps one
// (or notes that a build began, or failed), POST ReadingReadPath hands out the
// last whole one with its age. They are held in the Engine's memory and never
// in a table, need no owned fleet and open no database; an Engine that
// restarts holds none until its workers put again, which a read says (None).
// A read that finds one stale says so to the stream (spec.MovedReading), so
// the fleet's worker builds the next: a quiet fleet has no other event, and
// nothing is built while nobody reads. What a fleet's worker did with a Command
// (commands.go) is in no reading begun before it, so such a one is handed out
// with no report: whoever asks reads the fleet itself until the next.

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
	// begun is when the build under way began, by the Engine's clock; since is
	// when what the reading holds began to be read; and changed is when a
	// Command last did something to the fleet.
	begun, since, changed time.Time
}

// outdated is whether k was read before the last Command did what it did.
func (k *fleetReading) outdated() bool {
	return !k.changed.IsZero() && !k.since.After(k.changed)
}

// put is m taken in: a build begun leaves the reading as it was, rebuilding;
// a failed one leaves it as it was, saying why; a whole one replaces it. One
// of the time held already is that reading worded again (an agent's turn
// began, or a round read some of its agents): what it holds is no newer, and
// a build under way still is.
func (h *readings) put(m spec.EngineReadingPut) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.of(m.Project)
	switch {
	case m.Building:
		k.rebuilding, k.begun = true, h.now()
	case m.Failed != "":
		k.rebuilding, k.failed = false, m.Failed
	case k.report != nil && m.Report != nil && m.At.Equal(k.at):
		k.report, k.world = m.Report, m.World
	default:
		since := m.At // a whole read's time is its end, and it began when its build did
		if k.rebuilding && k.begun.Before(since) {
			since = k.begun
		}
		*k = fleetReading{at: m.At, report: m.Report, world: m.World, since: since, changed: k.changed}
	}
}

// of is what is held of project, made where nothing is; h.mu is held.
func (h *readings) of(project string) *fleetReading {
	k := h.by[project]
	if k == nil {
		k = &fleetReading{}
		h.by[project] = k
	}
	return k
}

// change is a Command that did something to project now: the reading held is
// from before it, and the next read asks for another.
func (h *readings) change(project string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.of(project)
	k.changed, k.asked = h.now(), time.Time{}
}

// read is project's reading as it is now: None where the Engine holds no
// whole one, whatever it was told of builds begun or failed since. A stale one
// no build is under way for is told to h.stale. An outdated one is stale, and
// its report is left out: it says of an agent what a Command has changed.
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
	if k.outdated() {
		out.Stale, out.Report = true, nil
	}
	ask := out.Stale && !k.rebuilding && now.Sub(k.asked) >= spec.ReadingStaleAfter
	if ask {
		k.asked = now
	}
	return out, ask
}

// readingRoutes adds the readings' put and read to mux, its clock now, a stale
// read told to k where it takes that (staleTeller), and gives them back for the
// Commands to tell (readings.change).
func readingRoutes(mux *http.ServeMux, k Keeper, now func() time.Time) *readings {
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
	return h
}
