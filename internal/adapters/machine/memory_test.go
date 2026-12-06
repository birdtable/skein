package machine

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/memory"
)

func u64(n uint64) *uint64 { return new(n) }

// A-31 (#3543): the memory guard's words for recorded readings are the ones
// skein's own readers gave. PSI's ten-second averages past 10% are elevated
// (some task) and high (every task); macOS's levels 1, 2 and 4 are normal,
// elevated and high, and a level skein does not know is unread. Memory in use
// is Total less Available on Linux, and unread on macOS, said so.
//
// What it costs when this fails: the guard holds or lets starts through on a
// word that moved with the library, and a Mac's memory in use reads as a
// figure it never gave.
func TestTheGuardsWordsForRecordedReadings(t *testing.T) {
	t.Parallel()
	boot := time.Unix(1792000000, 0)
	base := memory.Reading{Total: 1000 << 10, Available: u64(400 << 10), SwapUsed: u64(60 << 10), Boot: boot}
	for _, c := range []struct {
		goos string
		p    memory.Pressure
		want string
	}{
		{"linux", memory.Pressure{Known: true, Some10: 12, Full10: 1}, "elevated"},
		{"linux", memory.Pressure{Known: true, Some10: 40, Full10: 12}, "high"},
		{"linux", memory.Pressure{Known: true, Some10: 10, Full10: 10}, "normal"},
		{"darwin", memory.Pressure{Known: true, Level: 1}, "normal"},
		{"darwin", memory.Pressure{Known: true, Level: 2}, "elevated"},
		{"darwin", memory.Pressure{Known: true, Level: 4}, "high"},
		{"darwin", memory.Pressure{Known: true, Level: 3}, ""},
	} {
		r := base
		r.Pressure = c.p
		var i Info
		fill(&i, r, nil, c.goos)
		if i.Pressure != c.want || i.RAM != 1000<<10 || *i.Available != 400<<10 || *i.Swap != 60<<10 || i.Boot == nil || !i.Boot.Equal(boot) {
			t.Errorf("%s %+v: %+v, want %q", c.goos, c.p, i, c.want)
		}
		if c.want == "" && !slices.ContainsFunc(i.Unread, func(u string) bool { return strings.Contains(u, "level 3") }) {
			t.Errorf("level 3 is not said unread: %v", i.Unread)
		}
		switch c.goos {
		case "linux":
			if i.Used == nil || *i.Used != 600<<10 || len(i.Unread) != 0 {
				t.Errorf("linux: used %v, unread %v", i.Used, i.Unread)
			}
		case "darwin":
			if i.Used != nil || !slices.Contains(i.Unread, usedUnread) {
				t.Errorf("darwin: used %v, unread %v", i.Used, i.Unread)
			}
		}
	}
	if p := i0("darwin", base).Reading(); p.Pressure.Word != "" || *p.Available != 400<<10 {
		t.Errorf("the guard's reading: %+v", p)
	}
}

// A-31 (#3543): a reading with no pressure, Linux without
// /proc/pressure/memory, leaves pressure unread and the rest read; a boot
// time not given reads as "boot time: …", the line a crash's check looks
// for; a reading that failed whole leaves every figure nil and says so.
//
// What it costs when this fails: a kernel with no PSI reads as no memory at
// all, or as normal pressure it never reported.
func TestAReadingWithNoPressureLeavesTheRestRead(t *testing.T) {
	t.Parallel()
	r := memory.Reading{Total: 16 << 30, Available: u64(8 << 30), SwapUsed: u64(0),
		Unread: []string{"Pressure: open /proc/pressure/memory: no such file or directory", "Boot: /proc/stat has no btime"}}
	i := i0("linux", r)
	if i.Pressure != "" || i.RAM != 16<<30 || *i.Available != 8<<30 || *i.Used != 8<<30 || *i.Swap != 0 || i.Boot != nil {
		t.Errorf("%+v", i)
	}
	if want := []string{"Pressure: open /proc/pressure/memory: no such file or directory", "boot time: /proc/stat has no btime"}; !slices.Equal(i.Unread, want) {
		t.Errorf("unread %q, want %q", i.Unread, want)
	}

	var none Info
	fill(&none, memory.Reading{}, errors.ErrUnsupported, "windows")
	if none.RAM != 0 || none.Available != nil || none.Swap != nil || none.Used != nil || none.Boot != nil || none.Pressure != "" ||
		len(none.Unread) != 2 || !strings.HasPrefix(none.Unread[1], "boot time:") {
		t.Errorf("a failed read: %+v", none)
	}
}

// i0 is r filled into a fresh Info for goos.
func i0(goos string, r memory.Reading) Info {
	var i Info
	fill(&i, r, nil, goos)
	return i
}
