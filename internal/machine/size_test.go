package machine

import (
	"strings"
	"testing"
)

// A-18. A size reads in units of 1024 however its unit is spelled, as skein
// has always read it: 64G, 64GB, 64GiB and 64g are the one byte count, a
// space before the unit is taken, and a bare number is bytes. A size that
// is no size is refused, naming it.
//
// What it costs when this fails: every memory budget in every machine.toml
// shrinks by 7% (64G read as 64e9), or a typo reads as a size.
func TestASizeReadsInUnitsOf1024HoweverItsUnitIsSpelled(t *testing.T) {
	t.Parallel()
	const g64 = 64 << 30
	for in, want := range map[string]int64{
		"64G": g64, "64GB": g64, "64GiB": g64, "64g": g64, "64 G": g64, " 64gib ": g64,
		"68719476736": g64,
		"512M":        512 << 20, "1.5G": 3 << 29, "2T": 2 << 40, "4K": 4 << 10, "0": 0,
	} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("%q: %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "lots", "-1G", "-5", "NaN", "64X", "G", "1e30"} {
		if got, err := ParseSize(in); err == nil || !strings.Contains(err.Error(), "is not a size") {
			t.Errorf("%q: %d, %v; want a refusal", in, got, err)
		}
	}
}
