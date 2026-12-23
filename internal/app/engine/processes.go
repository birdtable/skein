package engine

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// routesShown is how many routes' calls the block names, the busiest first.
const routesShown = 12

// processLines is the Processes part of the block: a line for the Engine and
// each process it started, its footprint (what the system counts it, as
// `footprint -p` does) before its RSS (which counts memory the allocator
// freed and the system has not taken back), then its own Go heap where it
// said it. A fleet's loop inside the Engine is a line with no figure, since
// what it holds is in the Engine's.
func processLines(ps []spec.EngineProcess) []string {
	ls := []string{"Processes"}
	if len(ps) == 0 {
		return append(ls, "  none read")
	}
	for _, p := range ps {
		if p.Role == spec.ProcessLoop {
			ls = append(ls, fmt.Sprintf("  %-18s in the Engine, its memory in the Engine's", p.Role+" "+p.Fleet))
			continue
		}
		name := p.Role
		if p.Name != "" {
			name += " " + p.Name
		}
		l := fmt.Sprintf("  %-18s pid %-6d footprint %s · RSS %s", name, p.PID, size(p.Footprint), size(p.RSS))
		if p.GoHeapInuse != nil && p.GoSys != nil {
			l += fmt.Sprintf(" · Go heap %s, %s from the system", size(p.GoHeapInuse), size(p.GoSys))
		} else if p.Role == spec.ProcessChild {
			l += " · Go heap not told"
		}
		ls = append(ls, l)
		for _, u := range p.Unread {
			ls = append(ls, "    unread: "+u)
		}
	}
	return ls
}

// routeLines is the Door calls part of the block: each route by asker, the
// calls of the last minute and in all, the mean time, the median and the
// 99th percentile of the latest calls, and the longest.
func routeLines(rs []spec.EngineRoute) []string {
	ls := []string{"Door calls"}
	if len(rs) == 0 {
		return append(ls, "  none yet")
	}
	for i, r := range rs {
		if i == routesShown {
			ls = append(ls, fmt.Sprintf("  %d more routes by asker", len(rs)-routesShown))
			break
		}
		ls = append(ls, fmt.Sprintf("  %-28s %-26s %d a minute (%d in all) · mean %.1f ms, median %.1f ms, p99 %.1f ms, longest %.1f ms",
			r.Route, r.Asker, r.CallsMinute, r.Calls, r.MeanMS, r.P50MS, r.P99MS, r.MaxMS))
	}
	return ls
}
