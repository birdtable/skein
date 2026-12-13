package door

// The reading each fleet's worker last built: POST ReadingPutPath keeps one
// (or notes that a build began, or failed), POST ReadingReadPath hands out the
// last whole one with its age. They are held in the Engine's memory and never
// in a table, need no owned fleet and open no database; an Engine that
// restarts holds none until its workers put again, which a read says (None).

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

// readings is what the Engine holds of each fleet's reading.
type readings struct {
	now func() time.Time
	mu  sync.Mutex
	by  map[string]*fleetReading
}

// fleetReading is one fleet's last whole reading, whether the next is
// building, and when a Command of the fleet was last applied.
type fleetReading struct {
	at         time.Time
	report     []byte
	world      []byte
	rebuilding bool
	failed     string
	changed    time.Time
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
		*k = fleetReading{at: m.At, report: m.Report, world: m.World, changed: k.changed}
	}
}

// applied notes that a Command of project was applied now: a reading built
// before it is handed out stale, so no command shows the fleet as it was
// before the person's own last command.
func (h *readings) applied(project string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := h.by[project]
	if k == nil {
		k = &fleetReading{}
		h.by[project] = k
	}
	k.changed = h.now()
}

// read is project's reading as it is now: None where the Engine holds no
// whole one, whatever it was told of builds begun or failed since; stale
// past the limit, or where it was built before the fleet's last applied
// Command.
func (h *readings) read(project string) spec.EngineReading {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := spec.EngineReading{Contract: spec.DoorVersion}
	k := h.by[project]
	if k == nil || k.report == nil {
		out.None = true
		return out
	}
	out.At, out.Report, out.World, out.Rebuilding, out.Failed = k.at, k.report, k.world, k.rebuilding, k.failed
	out.Stale = h.now().Sub(k.at) > spec.ReadingStaleAfter || k.at.Before(k.changed)
	return out
}

// readingRoutes adds the readings' put and read to mux, its clock now, and
// is what they hold, which the Commands tell of each one applied.
func readingRoutes(mux *http.ServeMux, now func() time.Time) *readings {
	h := &readings{now: now, by: map[string]*fleetReading{}}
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
