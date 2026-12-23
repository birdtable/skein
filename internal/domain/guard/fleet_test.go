package guard

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

func i64(v int64) *int64 { return &v }

func fleet(running int) *contract.Fleet {
	return &contract.Fleet{Running: running, ByTeam: map[string]int{"shop": 2}, ByKind: map[string]int{"scout": 2},
		Machine: 12, MachineBy: map[string]int{"acme": 9, "tidy": 3}}
}

// Each of the start's guards over the fleet: it refuses with its reason
// and refuses when the start would take it past its limit, passes just
// below it, and refuses as unread, failed, naming what it could not read.
//
// What it costs when this fails: a start goes past the cap, a team's share
// or the machine's memory, which is the night of 19 October again, or a
// guard that could not read lets the start through.
func TestEachGuardRefusesWithItsReason(t *testing.T) {
	ctx := context.Background()
	twelve := 12
	paused := func(context.Context) (PhaseReading, error) {
		return PhaseReading{Name: "paused", Decision: "AC-12", Known: true, Roles: []string{"lead"}}, nil
	}
	// cachedFor is paused, read from skein's cache, which the remote said age ago
	cachedFor := func(age time.Duration) func(context.Context) (PhaseReading, error) {
		return func(context.Context) (PhaseReading, error) {
			return PhaseReading{Name: "paused", Decision: "AC-12", Known: true, Roles: []string{"lead"}, Cached: true, Age: age}, nil
		}
	}
	mem := func(avail, swap int64, pressure string) func() spec.MemoryReading {
		return func() spec.MemoryReading {
			return machine.Info{Available: i64(avail), Swap: i64(swap), Pressure: pressure}.Reading()
		}
	}
	floor := (&roster.Memory{Available: "6G", SwapUsed: "4G", Pressure: "critical"}).Limits()
	unread := func() spec.MemoryReading { return machine.Info{}.Reading() }
	disk20 := (roster.Machine{}).DiskLimits()
	disk := func(free int64) func() spec.DiskReading {
		return func() spec.DiskReading { return spec.DiskReading{Path: "/state", Free: i64(free)} }
	}
	cases := []struct {
		name string
		g    contract.Guard
		s    contract.Start
		code int
		says string
	}{
		{"cap", Cap{Max: 3}, contract.Start{Fleet: fleet(3)}, ending.Code(ending.Refused), "cap 3 reached (3 running)"},
		{"cap below", Cap{Max: 3}, contract.Start{Fleet: fleet(2)}, 0, "2 of cap 3"},
		{"cap uncounted", Cap{Max: 3}, contract.Start{Fleet: &contract.Fleet{Unread: "tmux did not answer"}}, ending.Code(ending.Failed), "tmux did not answer"},
		{"cap no fleet", Cap{Max: 3}, contract.Start{}, ending.Code(ending.Failed), "not counted"},
		{"cap zero", Cap{}, contract.Start{Fleet: fleet(0)}, ending.Code(ending.Failed), "at least 1"},
		{"share", Share{Cap: 4, Shares: map[string]float64{"shop": 0.5}}, contract.Start{Team: "shop", Fleet: fleet(2)}, ending.Code(ending.Refused), "team shop's share 0.5 of cap 4 is 2, and 2 run"},
		{"share room", Share{Cap: 12, Shares: map[string]float64{"shop": 0.5}}, contract.Start{Team: "shop", Fleet: fleet(2)}, 0, "2 of 6"},
		{"share no team", Share{}, contract.Start{}, 0, "in no team"},
		{"share unknown team", Share{Cap: 4}, contract.Start{Team: "web", Fleet: fleet(0)}, ending.Code(ending.Failed), "not in skein.toml's [teams]"},
		{"kind", KindMax{}, contract.Start{Kind: "scout", KindMax: 2, Fleet: fleet(0)}, ending.Code(ending.Refused), "kind scout runs 2 of its max 2"},
		{"kind room", KindMax{}, contract.Start{Kind: "scout", KindMax: 3, Fleet: fleet(0)}, 0, "2 of max 3"},
		{"kind none", KindMax{}, contract.Start{Kind: "builder"}, 0, "no max"},
		{"phase", Phase{Read: paused}, contract.Start{Kind: "builder"}, ending.Code(ending.Refused), "phase paused (AC-12) allows no builder"},
		{"phase allows", Phase{Read: paused}, contract.Start{Kind: "lead"}, 0, "allows lead"},
		{"phase cached", Phase{Read: cachedFor(10 * time.Minute)}, contract.Start{Kind: "builder"}, ending.Code(ending.Refused), "phase paused (AC-12), as cached 10 min ago, allows no builder"},
		{"phase cached now", Phase{Read: cachedFor(20 * time.Second)}, contract.Start{Kind: "builder"}, ending.Code(ending.Refused), "phase paused (AC-12), as cached under a minute ago, allows no builder"},
		{"phase cached hours", Phase{Read: cachedFor(3*time.Hour + 5*time.Minute)}, contract.Start{Kind: "builder"}, ending.Code(ending.Refused), "as cached 3 h ago"},
		{"phase none", Phase{}, contract.Start{Kind: "builder"}, 0, "always building"},
		{"phase unread", Phase{Read: func(context.Context) (PhaseReading, error) { return PhaseReading{}, errors.New("404") }}, contract.Start{}, ending.Code(ending.Failed), "404"},
		{"phase no table", Phase{Read: func(context.Context) (PhaseReading, error) { return PhaseReading{Name: "frozen"}, nil }}, contract.Start{}, ending.Code(ending.Failed), "no [states.frozen] table"},
		{"machine", Machine{Cap: &twelve}, contract.Start{Fleet: fleet(9)}, ending.Code(ending.Refused), "machine cap 12 reached (acme 9, tidy 3)"},
		{"machine none", Machine{}, contract.Start{}, 0, "no cap"},
		{"machine uncounted", Machine{Cap: &twelve}, contract.Start{Fleet: &contract.Fleet{MachineUnread: "superset holds tidy"}}, ending.Code(ending.Failed), "superset holds tidy"},
		{"machine no fleet", Machine{Cap: &twelve}, contract.Start{}, ending.Code(ending.Failed), "not counted"},
		{"memory none", Memory{}, contract.Start{}, 0, "no memory guard"},
		{"memory floor", Memory{Limits: floor, Read: mem(6<<30+100<<20, 0, "normal")}, contract.Start{Kind: "builder", Fleet: fleet(0)}, ending.Code(ending.Refused), "150 MiB short of the 6G floor"},
		{"memory room", Memory{Limits: floor, Read: mem(7<<30, 0, "normal")}, contract.Start{Kind: "builder", Fleet: fleet(0)}, 0, "above the floor"},
		{"memory swap", Memory{Limits: floor, Read: mem(9<<30, 5<<30, "normal")}, contract.Start{Fleet: fleet(0)}, ending.Code(ending.Refused), "swap in use is 5.0 GiB, above swap_used 4G"},
		{"memory pressure", Memory{Limits: floor, Read: mem(9<<30, 0, "high")}, contract.Start{Fleet: fleet(0)}, ending.Code(ending.Refused), "pressure is high"},
		{"memory pressure unread", Memory{Limits: floor, Read: unread}, contract.Start{}, ending.Code(ending.Failed), "pressure: "},
		{"memory swap unread", Memory{Limits: (&roster.Memory{SwapUsed: "4G"}).Limits(), Read: unread}, contract.Start{}, ending.Code(ending.Failed), "swap_used: "},
		{"memory available unread", Memory{Limits: (&roster.Memory{Available: "6G"}).Limits(), Read: unread}, contract.Start{}, ending.Code(ending.Failed), "available: "},
		{"memory no reader", Memory{Limits: floor}, contract.Start{}, ending.Code(ending.Failed), "reader is missing"},
		{"disk", Disk{Limits: disk20, Read: disk(19 << 30)}, contract.Start{}, ending.Code(ending.Refused), "disk below floor: 19 GiB free on /state, under skein's default floor of 20G"},
		{"disk set", Disk{Limits: (roster.Machine{Disk: &roster.Disk{Available: "100G"}}).DiskLimits(), Read: disk(60 << 30)}, contract.Start{}, ending.Code(ending.Refused), "under machine.toml's floor of 100G"},
		{"disk room", Disk{Limits: disk20, Read: disk(21 << 30)}, contract.Start{}, 0, "disk: 21 GiB free on /state, above skein's default floor of 20G"},
		{"disk off", Disk{}, contract.Start{}, 0, "no disk guard"},
		{"disk unread", Disk{Limits: disk20, Read: func() spec.DiskReading { return spec.DiskReading{Path: "/state", Unread: "statfs: input/output error"} }}, contract.Start{}, ending.Code(ending.Failed), "free space of /state could not be read: statfs: input/output error"},
		{"disk no reader", Disk{Limits: disk20}, contract.Start{}, ending.Code(ending.Failed), "disk reader is missing"},
	}
	for _, c := range cases {
		v := c.g.Check(ctx, c.s)
		if v.Code() != c.code || !strings.Contains(v.Reason, c.says) {
			t.Errorf("%s: exit %d %q, want %d and %q", c.name, v.Code(), v.Reason, c.code, c.says)
		}
	}
}

// Admission by footprint: a machine 1.0 GB above the floor admits
// three builders at a p95 of 300 MB and refuses the fourth naming memory;
// a thin kind uses 250 MB and says so, and per_start replaces it.
//
// What it costs when this fails: the thirtieth agent starts into swap.
func TestAdmissionSubtractsEachStartOfTheRound(t *testing.T) {
	ctx := context.Background()
	g := Memory{Limits: (&roster.Memory{Available: "6G"}).Limits(),
		Read: func() spec.MemoryReading { return machine.Info{Available: i64(7 << 30)}.Reading() },
		Footprint: func(kind string) (int64, int, bool) {
			if kind == "builder" {
				return 300 << 20, 10080, true
			}
			return 0, 12, false
		}}
	f := &contract.Fleet{}
	for i := range 4 {
		s := contract.Start{Kind: "builder", Project: "acme", Fleet: f}
		v := g.Check(ctx, s)
		if i < 3 && v.Refused || i == 3 && (!v.Refused || !strings.Contains(v.Reason, "memory:")) {
			t.Fatalf("start %d: %+v", i+1, v)
		}
		if !v.Refused {
			f.Admit(s, v.Bytes)
		}
	}
	if f.Reserved != 900<<20 || f.Running != 3 || f.ByKind["builder"] != 3 || f.MachineBy["acme"] != 3 {
		t.Errorf("%+v", f)
	}
	v := g.Check(ctx, contract.Start{Kind: "scout", Fleet: &contract.Fleet{}})
	if v.Bytes != DefaultPerStart || !strings.Contains(v.Reason, "thin") {
		t.Errorf("thin: %+v", v)
	}
	g.Limits = (&roster.Memory{Available: "6G", PerStart: "400M"}).Limits()
	if v := g.Check(ctx, contract.Start{Kind: "scout", Fleet: &contract.Fleet{}}); v.Bytes != 400<<20 || !strings.Contains(v.Reason, "per_start 400M") {
		t.Errorf("per_start: %+v", v)
	}
}

// The share never rounds a team out of its last seat, and the guards that
// say "full" are the ones whose refusal holds the queue.
//
// What it costs when this fails: a team with a small share gets no seat at
// all and its agents never start, a guard that is not about room holds the
// queue as though the machine were full, or the plan names the guards in
// another order than decision 51's.
func TestSeatsAndRoom(t *testing.T) {
	for _, c := range []struct {
		share float64
		cap   int
		want  int
	}{{0.5, 12, 6}, {0.25, 12, 3}, {0.1, 4, 1}, {1, 3, 3}, {0.3, 10, 3}} {
		if got := contract.Seats(c.share, c.cap); got != c.want {
			t.Errorf("Seats(%g, %d) = %d, want %d", c.share, c.cap, got, c.want)
		}
	}
	for _, n := range Order {
		if Room(n) != (n == NameCap || n == NameMachine || n == NameMemory || n == NameDisk) {
			t.Errorf("Room(%s)", n)
		}
	}
	names := []string{Cap{}.Name(), Share{}.Name(), KindMax{}.Name(), Phase{}.Name(), Machine{}.Name(), Memory{}.Name(), Disk{}.Name(), (&Account{}).Name(), Holder{}.Name(), Setup{}.Name()}
	if strings.Join(names, " ") != strings.Join(Order, " ") {
		t.Errorf("%v against %v", names, Order)
	}
	if byProject(nil) != "none counted" {
		t.Error("byProject")
	}
}
