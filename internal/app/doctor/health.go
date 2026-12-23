package doctor

import (
	"slices"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DatabaseHealth is one database of the record: its size as last measured,
// nil where it was not or could not be, and its newest backup, nil where no
// backup folder is set. Unread says why a size could not be read (R5).
type DatabaseHealth struct {
	Database   string               `json:"database"`
	Bytes      *int64               `json:"bytes,omitempty"`
	MeasuredAt time.Time            `json:"measuredAt,omitzero"`
	Unread     string               `json:"unread,omitempty"`
	Backup     *spec.DatabaseBackup `json:"backup,omitempty"`
}

// Health is each of databases with the last of its sizes and its backup.
func Health(databases []string, sizes []spec.DatabaseSize, backups []spec.DatabaseBackup) []DatabaseHealth {
	out := make([]DatabaseHealth, 0, len(databases))
	for _, name := range databases {
		h := DatabaseHealth{Database: name}
		for _, s := range sizes {
			if s.Database != name || !s.MeasuredAt.After(h.MeasuredAt) {
				continue
			}
			h.MeasuredAt, h.Unread, h.Bytes = s.MeasuredAt, s.Unread, nil
			if s.Unread == "" {
				h.Bytes = &s.Bytes
			}
		}
		if i := slices.IndexFunc(backups, func(b spec.DatabaseBackup) bool { return b.Database == name }); i >= 0 {
			h.Backup = &backups[i]
		}
		out = append(out, h)
	}
	return out
}

// Line is h on one line, its backup's age as at now.
func (h DatabaseHealth) Line(now time.Time) string {
	line := h.Database + "  "
	switch {
	case h.Unread != "":
		line += "size unread: " + h.Unread
	case h.Bytes == nil:
		line += "size not measured yet"
	default:
		line += humanize.IBytes(uint64(max(*h.Bytes, 0)))
	}
	switch b := h.Backup; {
	case b == nil:
		return line
	case b.Error != "":
		return line + "  backup unread: " + b.Error
	case b.Taken.IsZero():
		return line + "  no backup yet"
	default:
		return line + "  backed up " + Age(now.Sub(b.Taken)) + " ago"
	}
}
