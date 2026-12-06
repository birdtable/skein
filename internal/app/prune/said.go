package prune

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/dustin/go-humanize"
)

// diskEntries is the most entries walked in one agent's scratch and tmp,
// so a huge scratch costs a bounded read and says "at least".
const diskEntries = 100_000

// Said is the disk of project as status and report say it (#3481): the free
// space r against the floor of limits, whose reading failed with limitsErr,
// then the total of the agents folder and each agent that holds anything,
// with its largest items. What could not be read says so (R5).
func Said(r spec.DiskReading, limits *spec.DiskLimits, limitsErr error, agents, project string) []string {
	var out []string
	if r.Free == nil {
		out = append(out, "free: not read: "+r.Unread)
	} else {
		line := fmt.Sprintf("free: %s on %s", size(*r.Free), r.Path)
		switch {
		case limitsErr != nil:
			line += ", the floor not read: " + limitsErr.Error()
		case limits != nil && limits.Available.OK:
			line += ", floor " + limits.Available.Text
			if *r.Free < limits.Available.Bytes {
				line += ": below the floor, so starts are queued"
			}
		}
		out = append(out, line)
	}
	held, err := Measure(agents, diskEntries)
	if err != nil {
		return append(out, "scratch and tmp: not read: "+err.Error())
	}
	var total int64
	atLeast := false
	var each []string
	for _, h := range held {
		total += h.Bytes
		atLeast = atLeast || h.AtLeast
		if h.Bytes == 0 && h.Unread == "" {
			continue
		}
		var parts []string
		for _, p := range h.Largest {
			parts = append(parts, p.Name+" "+size(p.Bytes))
		}
		line := h.Agent + ": " + sized(h.Bytes, h.AtLeast)
		if len(parts) > 0 {
			line += " (" + strings.Join(parts, ", ") + ")"
		}
		if h.Unread != "" {
			line += ", partly not read: " + h.Unread
		}
		each = append(each, line)
	}
	out = append(out, "scratch and tmp, "+project+": "+sized(total, atLeast))
	return append(out, each...)
}

func size(n int64) string { return humanize.IBytes(uint64(max(n, 0))) }

func sized(n int64, atLeast bool) string {
	if atLeast {
		return "at least " + size(n)
	}
	return size(n)
}
