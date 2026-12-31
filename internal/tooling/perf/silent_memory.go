package perf

// The silent budget's memory figure: the memory of the Engine and of
// skein-database at rest, the quiet fleet's database open. It is a read of
// the process by ReadPid, the figure go-proc's Footprint gives on this
// system (Pss on Linux, the physical footprint on macOS), so a system that
// gives none has the figure unread, never 0 (R5). Limits are set from the
// hosted run, per system, and the design's targets sit beside them in
// silent.json: the Engine 400 MB with four fleets.

import "fmt"

// SilentMemory is the memory figure, in megabytes.
const SilentMemory = "memory_mb"

// bytesPerMB is the megabyte the table prints.
const bytesPerMB = 1 << 20

// MemoryFigure is name's figure of of from one read of it: its memory in
// megabytes, or unread for why the system gave none.
func MemoryFigure(name, of string, r PidRead) Figure {
	if !r.MemoryRead {
		return Figure{Name: name, Of: of, Unread: first(r.MemoryUnread)}
	}
	return Figure{Name: name, Of: of, Value: float64(r.Memory) / bytesPerMB, Read: true}
}

// SampleMemory reads each process of watched once and is its name figure,
// in watched's order. A process the read cannot find is an error: a run
// that lost its Engine measured nothing.
func SampleMemory(name string, watched []Watched, read ReadPid) ([]Figure, error) {
	out := make([]Figure, 0, len(watched))
	for _, w := range watched {
		r, err := read(w.PID)
		if err != nil {
			return nil, fmt.Errorf("perf: the %s's memory: %w", w.Of, err)
		}
		out = append(out, MemoryFigure(name, w.Of, r))
	}
	return out, nil
}
