package prune

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/dustin/go-humanize"
)

// diskEntries is the most entries walked in one agent's scratch and tmp,
// so a huge scratch costs a bounded read and says "at least".
const diskEntries = 100_000

// NotWeighed is Said's line for folders the Engine has yet to weigh.
const NotWeighed = "scratch and tmp: not read: the Engine has not weighed the agents' folders yet"

// Agents is where Said reads project's agents' folders: walked under Dirs'
// state folder, or, when Kept, as the Engine last weighed them (Weigh),
// said with how long before Now.
type Agents struct {
	Dirs    paths.Dirs
	Project string
	Kept    bool
	Now     time.Time
}

// Said is the disk of a.Project: the free space r against the floor of
// limits, whose reading failed with limitsErr, then the total of the agents'
// folders and each agent that holds anything, with its largest items. What
// could not be read says so (R5): a weight never kept, or kept unreadable,
// is not read, never nothing held.
func Said(r spec.DiskReading, limits *spec.DiskLimits, limitsErr error, a Agents) []string {
	lines, _ := SaidPast(r, limits, limitsErr, a, Past{})
	return lines
}

// A Past is the size past which an agent's scratch and tmp are warned of: bytes, and
// files and folders. Zero warns of none.
type Past struct{ Bytes, Files int64 }

// entries is the most entries a walk that judges by p takes in one agent's folders: one
// more than its limit where that is past diskEntries, so a folder over it is seen to be.
func (p Past) entries() int {
	return max(diskEntries, int(min(p.Files, math.MaxInt32-1))+1)
}

// warnings is one for each of held past p.
func (p Past) warnings(held []Held) []string {
	var out []string
	for _, h := range held {
		if p.Bytes > 0 && h.Bytes > p.Bytes {
			out = append(out, fmt.Sprintf("%s's scratch and tmp hold %s, past %s ([guards] scratch_warn_bytes)", h.Agent, sized(h.Bytes, h.AtLeast), size(p.Bytes)))
		}
		if p.Files > 0 && int64(h.Entries) > p.Files {
			out = append(out, fmt.Sprintf("%s's scratch and tmp hold more than %s files and folders ([guards] scratch_warn_files)", h.Agent, humanize.Comma(p.Files)))
		}
	}
	return out
}

// SaidPast is Said, and from the same walk a warning for each agent whose folders hold
// more than past. Folders as the Engine last weighed them (Kept) warn of none.
func SaidPast(r spec.DiskReading, limits *spec.DiskLimits, limitsErr error, a Agents, past Past) (lines, warnings []string) {
	out := freeLine(r, limits, limitsErr)
	if !a.Kept {
		held, err := Measure(context.Background(), filepath.Join(a.Dirs.State, a.Project, "agents"), past.entries()) //nolint:forbidigo // doctor's read, which has no context of its own
		if err != nil {
			return append(out, "scratch and tmp: not read: "+err.Error()), nil
		}
		return append(out, heldLines(held, a.Project, "")...), past.warnings(held)
	}
	m, err := Kept(a.Dirs, a.Project)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return append(out, NotWeighed), nil
	case err != nil:
		return append(out, "scratch and tmp: not read: "+err.Error()), nil
	case m.Unread != "":
		return append(out, "scratch and tmp: not read: "+m.Unread), nil
	}
	return append(out, heldLines(m.Held, a.Project, ", weighed "+ago(a.Now.Sub(m.At))+" ago")...), nil
}

// freeLine is the free space r against the floor of limits.
func freeLine(r spec.DiskReading, limits *spec.DiskLimits, limitsErr error) []string {
	if r.Free == nil {
		return []string{"free: not read: " + r.Unread}
	}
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
	return []string{line}
}

// heldLines is the total of held and each agent that holds anything, with
// its largest items; when is said after the total.
func heldLines(held []Held, project, when string) []string {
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
	return append([]string{"scratch and tmp, " + project + ": " + sized(total, atLeast) + when}, each...)
}

// ago is d to the minute, a second under one.
func ago(d time.Duration) string {
	if d < time.Minute {
		return max(d, 0).Round(time.Second).String()
	}
	return d.Round(time.Minute).String()
}

func size(n int64) string { return humanize.IBytes(uint64(max(n, 0))) }

func sized(n int64, atLeast bool) string {
	if atLeast {
		return "at least " + size(n)
	}
	return size(n)
}
