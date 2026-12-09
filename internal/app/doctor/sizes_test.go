package doctor

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each database is said with its newest size and its growth a day over the
// days it was read, a database past the limit is warned of, and a size or
// growth that could not be read is said unread, never 0. The report's one
// line sums them and names the fastest.
//
// What it costs when this fails: a database that fills the disk is said to
// grow by nothing, or one doctor could not measure reads as empty.
func TestEachDatabaseIsSaidWithItsGrowth(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	row := func(db string, days int, n int64, unread string) spec.DatabaseSize {
		d := day.AddDate(0, 0, days)
		return spec.DatabaseSize{Machine: "box", Database: db, Day: d, MeasuredAt: d, Bytes: n, Unread: unread}
	}
	const mib = 1 << 20
	rows := []spec.DatabaseSize{
		row("fleet-acme", 0, 100*mib, ""), row("fleet-acme", 4, 300*mib, ""), row("fleet-acme", 6, 400*mib, ""),
		row("fleet-tidy", 0, 50*mib, ""), row("fleet-tidy", 2, 40*mib, ""), row("fleet-tidy", 3, 0, "permission denied"),
		row("fleet-new", 6, 8*mib, ""),
		row("machine", 5, 0, "no such file"),
	}
	lines, warnings := SizeLines(rows, 10*mib)
	want := []string{
		"database fleet-acme: 400 MiB, +50 MiB a day over 6 days",
		"database fleet-new: 8.0 MiB, growth unread: measured on one day",
		"database fleet-tidy: 40 MiB, -5.0 MiB a day over 2 days; the newest measure unread: permission denied",
		"database machine: size unread: no such file",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("lines:\n%q\nwant\n%q", lines, want)
	}
	if want := []string{"database fleet-acme grows 50 MiB a day, past 10 MiB ([disk] store_growth)"}; !slices.Equal(warnings, want) {
		t.Errorf("warnings %q, want %q", warnings, want)
	}
	if _, warnings := SizeLines(rows, 0); len(warnings) != 0 {
		t.Errorf("store_growth 0 warns %q, want none", warnings)
	}
	if got, want := GrowthLine(rows), "databases: 448 MiB, +45 MiB a day, the most fleet-acme (+50 MiB); growth unread, measured on one day: fleet-new; size unread: machine"; got != want {
		t.Errorf("report:\n%s\nwant\n%s", got, want)
	}
	if lines, _ := SizeLines(nil, 10*mib); !slices.Equal(lines, []string{NoSizes}) || GrowthLine(nil) != NoSizes {
		t.Errorf("none measured: %q, %q", lines, GrowthLine(nil))
	}
}
