package doctor

// What doctor and the morning report say of the databases' sizes, which
// skein-engine measures into the machine's database a row a day (#747).

import (
	"fmt"
	"strings"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// GrowthDays is how many days back doctor and the report read each
// database's growth over.
const GrowthDays = 7

// NoSizes is what is said of the databases before the Engine has measured
// one.
const NoSizes = "databases: none measured yet"

// SizeLines is a line for each database in rows: its newest size read and
// its growth a day, and a warning for each that grows past limit bytes a
// day (0 warns of none). A size that could not be read is said unread,
// never 0, and so is the growth of one measured on one day alone.
func SizeLines(rows []spec.DatabaseSize, limit int64) (lines, warnings []string) {
	growth := spec.GrowthOf(rows)
	if len(growth) == 0 {
		return []string{NoSizes}, nil
	}
	for _, g := range growth {
		line := "database " + g.Database + ": "
		switch {
		case g.At.IsZero():
			lines = append(lines, line+"size unread: "+g.Unread)
			continue
		case g.Days == 0:
			line += ibytes(g.Bytes) + ", growth unread: measured on one day"
		default:
			line += fmt.Sprintf("%s, %s a day over %s", ibytes(g.Bytes), signed(g.PerDay), days(g.Days))
		}
		if g.Unread != "" {
			line += "; the newest measure unread: " + g.Unread
		}
		lines = append(lines, line)
		if limit > 0 && g.Days > 0 && g.PerDay > limit {
			warnings = append(warnings, fmt.Sprintf("database %s grows %s a day, past %s ([disk] store_growth)", g.Database, ibytes(g.PerDay), ibytes(limit)))
		}
	}
	return lines, warnings
}

// GrowthLine is the morning report's one line of the databases: all of
// them together, their growth a day, and the fastest; or what could not be
// read.
func GrowthLine(rows []spec.DatabaseSize) string {
	growth := spec.GrowthOf(rows)
	var total, perDay int64
	var unread, single []string
	fastest := spec.DatabaseGrowth{}
	for _, g := range growth {
		switch {
		case g.At.IsZero():
			unread = append(unread, g.Database)
			continue
		case g.Days == 0:
			single = append(single, g.Database)
		}
		total, perDay = total+g.Bytes, perDay+g.PerDay
		if g.Days > 0 && (fastest.Database == "" || g.PerDay > fastest.PerDay) {
			fastest = g
		}
	}
	if len(growth) == 0 {
		return NoSizes
	}
	line := "databases: " + ibytes(total)
	if fastest.Database != "" {
		line += fmt.Sprintf(", %s a day, the most %s (%s)", signed(perDay), fastest.Database, signed(fastest.PerDay))
	}
	if len(single) > 0 {
		line += "; growth unread, measured on one day: " + strings.Join(single, ", ")
	}
	if len(unread) > 0 {
		line += "; size unread: " + strings.Join(unread, ", ")
	}
	return line
}

// days is n days, or 1 day.
func days(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

func ibytes(n int64) string { return humanize.IBytes(uint64(max(n, 0))) }

// signed is n as a size with its sign: +1.0 MiB, or -512 KiB.
func signed(n int64) string {
	if n < 0 {
		return "-" + ibytes(-n)
	}
	return "+" + ibytes(n)
}
