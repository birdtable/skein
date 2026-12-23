package guard

// The start's checks over what already runs: the cap, the team's share, a
// kind's max, the phase, the machine cap, memory and disk. Each reads a Fleet the planner
// counted, so a guard is a pure function of what it is handed, and one
// round's starts count against the next start of the same round.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The guards' names, in the order a start is checked: the project's own limits
// first, then the phase, then the machine's. Order says what a refusal
// names first; every guard is asked whatever an earlier one says.
const (
	NameCap     = spec.GuardCap
	NameShare   = spec.GuardShare
	NameKind    = spec.GuardKind
	NamePhase   = spec.GuardPhase
	NameMachine = spec.GuardMachine
	NameMemory  = spec.GuardMemory
	NameDisk    = spec.GuardDisk
	NameAccount = spec.GuardAccount
	NameHolder  = spec.GuardHolder
	NameSetup   = spec.GuardSetup
)

// Order is the order a start is checked in, as the planner's registry adds them.
var Order = []string{ //nolint:gochecknoglobals // the start checks' order, which the registry, the codes and the docs read
	NameCap, NameShare, NameKind, NamePhase, NameMachine, NameMemory, NameDisk, NameAccount, NameHolder, NameSetup}

// Room is whether a refusal by the guard called name is the machine or the
// project being full (spec.GuardRoom).
func Room(name string) bool { return spec.GuardRoom(name) }

func refusedV(format string, a ...any) contract.Verdict {
	return contract.Verdict{Refused: true, Reason: fmt.Sprintf(format, a...)}
}

func noFleet(s contract.Start) (contract.Verdict, bool) {
	switch {
	case s.Fleet == nil:
		return unreadV("what runs was not counted"), true
	case s.Fleet.Unread != "":
		return unreadV("what runs could not be counted: %s", s.Fleet.Unread), true
	}
	return contract.Verdict{}, false
}

// Cap is the project's cap: never more of its agents at once.
type Cap struct{ Max int }

// Name is "cap".
func (Cap) Name() string { return NameCap }

// Check refuses a start that would take the project past its cap.
func (g Cap) Check(_ context.Context, s contract.Start) contract.Verdict {
	if v, bad := noFleet(s); bad {
		return v
	}
	if g.Max <= 0 {
		return unreadV("the fleet's cap is %d, and skein.toml must give one of at least 1", g.Max)
	}
	if s.Fleet.Running >= g.Max {
		return refusedV("cap %d reached (%d running)", g.Max, s.Fleet.Running).At(s.Fleet.Running, g.Max)
	}
	return contract.Verdict{Reason: fmt.Sprintf("%d of cap %d running", s.Fleet.Running, g.Max)}.At(s.Fleet.Running, g.Max)
}

// Share is each team's share of the cap: floor(share × cap) seats, and at
// least one, so a team is never shut out by rounding.
type Share struct {
	Cap    int
	Shares map[string]float64
}

// Name is "share".
func (Share) Name() string { return NameShare }

// Check refuses a start that would take its team past its share.
func (g Share) Check(_ context.Context, s contract.Start) contract.Verdict {
	if s.Team == "" {
		return contract.Verdict{Reason: "in no team"}
	}
	if v, bad := noFleet(s); bad {
		return v
	}
	share, ok := g.Shares[s.Team]
	if !ok {
		return unreadV("team %s is not in skein.toml's [teams]", s.Team)
	}
	seats, n := contract.Seats(share, g.Cap), s.Fleet.ByTeam[s.Team]
	if n >= seats {
		return refusedV("team %s's share %g of cap %d is %d, and %d run", s.Team, share, g.Cap, seats, n).At(n, seats)
	}
	return contract.Verdict{Reason: fmt.Sprintf("team %s: %d of %d running", s.Team, n, seats)}
}

// KindMax is a kind's max: never more of its instances at once.
type KindMax struct{}

// Name is "kind".
func (KindMax) Name() string { return NameKind }

// Check refuses a start past its kind's max, where one is set.
func (KindMax) Check(_ context.Context, s contract.Start) contract.Verdict {
	if s.KindMax <= 0 {
		return contract.Verdict{Reason: "no max for kind " + s.Kind}
	}
	if v, bad := noFleet(s); bad {
		return v
	}
	if n := s.Fleet.ByKind[s.Kind]; n >= s.KindMax {
		return refusedV("kind %s runs %d of its max %d", s.Kind, n, s.KindMax).At(n, s.KindMax)
	}
	return contract.Verdict{Reason: fmt.Sprintf("kind %s: %d of max %d", s.Kind, s.Fleet.ByKind[s.Kind], s.KindMax)}
}

// A PhaseReading is the live phase and what it allows.
type PhaseReading struct {
	Name, Decision string
	// Known is whether skein.toml has a [states.<name>] table: a phase
	// without one is unread, never "allow everything".
	Known bool
	// Roles are what the phase lets start: kinds, or "*".
	Roles []string
	// Cached is a reading from skein's cache, not from the remote on this
	// call, and Age how long ago the remote said it: a hold on it says so,
	// since the remote may have moved since.
	Cached bool
	Age    time.Duration
}

// Phase is the phase gate on a start. Read nil is a project with no
// [phase], which is always building, the only default.
type Phase struct {
	Read func(ctx context.Context) (PhaseReading, error)
}

// Name is "phase".
func (Phase) Name() string { return NamePhase }

// Check refuses a kind the phase does not allow, and every start when the
// phase could not be read.
func (g Phase) Check(ctx context.Context, s contract.Start) contract.Verdict {
	if g.Read == nil {
		return contract.Verdict{Reason: "no [phase] in skein.toml, so always building"}
	}
	p, err := g.Read(ctx)
	switch {
	case err != nil:
		return unreadV("the phase could not be read: %v", err)
	case !p.Known:
		return unreadV("phase %q has no [states.%s] table in skein.toml, so what it allows is not known", p.Name, p.Name)
	case slices.Contains(p.Roles, "*") || slices.Contains(p.Roles, s.Kind):
		return contract.Verdict{Reason: fmt.Sprintf("phase %s allows %s", p.Name, s.Kind)}
	}
	why := p.Name
	if p.Decision != "" {
		why += " (" + p.Decision + ")"
	}
	if p.Cached {
		why += ", " + cachedAgo(p.Age) + ","
	}
	return refusedV("phase %s allows no %s", why, s.Kind)
}

// cachedAgo is how old a cached phase is, in the words a hold says it: "as
// cached under a minute ago", "as cached 10 min ago", "as cached 2 h ago".
func cachedAgo(age time.Duration) string {
	switch {
	case age < time.Minute:
		return "as cached under a minute ago"
	case age < time.Hour:
		return fmt.Sprintf("as cached %d min ago", int(age/time.Minute))
	}
	return fmt.Sprintf("as cached %d h ago", int(age/time.Hour))
}

// Machine is the machine's cap, counted over every project, and the floors
// its places are shared by.
type Machine struct{ spec.Sharing }

// Name is "machine".
func (Machine) Name() string { return NameMachine }

// Check refuses a start that would take the machine past its cap, or into
// the unused floor of another fleet.
func (g Machine) Check(_ context.Context, s contract.Start) contract.Verdict {
	if g.Unread != "" {
		return unreadV("the machine's cap could not be derived: %s", g.Unread)
	}
	if g.Cap == nil {
		return contract.Verdict{Reason: "no cap in machine.toml"}
	}
	if s.Fleet == nil {
		return unreadV("the machine's sessions were not counted")
	}
	if s.Fleet.MachineUnread != "" {
		return unreadV("the machine's sessions could not be counted: %s", s.Fleet.MachineUnread)
	}
	if s.Fleet.Machine >= *g.Cap {
		return refusedV("machine cap %d reached (%s)", *g.Cap, byProject(s.Fleet.MachineBy)).At(s.Fleet.Machine, *g.Cap)
	}
	if ok, kept := (Places{Total: *g.Cap, Floors: g.Floors, Held: s.Fleet.MachineBy}).Take(s.Project); !ok {
		v := refusedV("machine cap %d: other fleets' floors keep %d of its places, and %d are free (%s)",
			*g.Cap, kept, *g.Cap-s.Fleet.Machine, byProject(s.Fleet.MachineBy)).At(s.Fleet.Machine, *g.Cap)
		v.Level.Kept = kept
		return v
	}
	return contract.Verdict{Reason: fmt.Sprintf("%d of machine cap %d", s.Fleet.Machine, *g.Cap)}.At(s.Fleet.Machine, *g.Cap)
}

func byProject(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	if len(parts) == 0 {
		return "none counted"
	}
	return strings.Join(parts, ", ")
}

// DefaultPerStart is the flat guess at one new session, for a kind with
// no samples (spec.DefaultPerStart).
const DefaultPerStart = spec.DefaultPerStart

// A Footprint is a kind's measured cost per agent: its p95 and how
// many samples it rests on. ok false is a kind with too few, thin.
type Footprint func(kind string) (p95 int64, samples int, ok bool)

// Memory is the memory guard with the projected footprint: every
// key [memory] sets is a reading that must be taken.
type Memory struct {
	// Limits is machine.toml's [memory], nil for no guard.
	Limits *spec.MemoryLimits
	Read   func() spec.MemoryReading
	// Footprint is the per-kind cost, nil until the sampler keeps
	// samples: every kind is thin.
	Footprint Footprint
}

// Name is "memory".
func (Memory) Name() string { return NameMemory }

// cost is what s is taken to need, and how that was decided.
func (g Memory) cost(kind string) (int64, string) {
	flat, how := DefaultPerStart, "250 MB, skein's flat guess"
	if p := g.Limits.PerStart; p.Text != "" && p.OK {
		flat, how = p.Bytes, "per_start "+p.Text
	}
	if g.Footprint != nil {
		if p95, n, ok := g.Footprint(kind); ok {
			return p95, fmt.Sprintf("%s's p95 of %s over %d samples", kind, size(p95), n)
		}
	}
	return flat, how + ", since " + kind + " has too few samples (thin)"
}

// size is n bytes in units of 1024 named for it, 79 MiB; a reading
// is never below 0.
func size(n int64) string { return humanize.IBytes(uint64(max(n, 0))) }

// Check refuses a start the machine's memory cannot take, naming the key.
func (g Memory) Check(_ context.Context, s contract.Start) contract.Verdict {
	if g.Limits == nil {
		return contract.Verdict{Reason: "no [memory] in machine.toml, so no memory guard"}
	}
	if g.Read == nil {
		return unreadV("the machine's memory reader is missing")
	}
	in := g.Read()
	cost, how := g.cost(s.Kind)
	l := g.Limits
	if l.Pressure.Word != "" {
		lv, want := in.Pressure.Level, l.Pressure.Level
		switch {
		case in.Pressure.Word == "" || lv < 0:
			return unreadV("pressure: the system's memory pressure could not be read")
		case lv >= want:
			return contract.Verdict{Refused: true, Bytes: cost, Reason: fmt.Sprintf("memory: pressure is %s, and machine.toml refuses at %s", in.Pressure.Word, l.Pressure.Word)}
		}
	}
	if l.SwapUsed.Text != "" {
		limit := l.SwapUsed.Bytes
		switch {
		case in.Swap == nil:
			return unreadV("swap_used: swap in use could not be read")
		case *in.Swap > limit:
			return contract.Verdict{Refused: true, Bytes: cost, Reason: fmt.Sprintf("memory: swap in use is %s, above swap_used %s", size(*in.Swap), l.SwapUsed.Text)}
		}
	}
	if l.Available.Text != "" {
		floor := l.Available.Bytes
		if in.Available == nil {
			return unreadV("available: what is available could not be read")
		}
		left := *in.Available - reservedOf(s.Fleet) - cost
		if left < floor && reclaims(in) {
			return contract.Verdict{Bytes: cost, Reason: fmt.Sprintf("memory: pressure is normal, so the %s floor does not hold: %s available, %s short of it, beside %s inactive, which the system takes back first (%s taken by this round, this start %s)",
				l.Available.Text, size(*in.Available), size(floor-left), size(*in.Inactive), size(reservedOf(s.Fleet)), how)}
		}
		if left < floor {
			return contract.Verdict{Refused: true, Bytes: cost, Reason: fmt.Sprintf("memory: %s short of the %s floor (%s available, %s taken by this round, this start %s)%s",
				size(floor-left), l.Available.Text, size(*in.Available), size(reservedOf(s.Fleet)), how, pressureSaid(in))}
		}
		return contract.Verdict{Bytes: cost, Reason: fmt.Sprintf("memory: %s above the floor after this start, %s", size(left-floor), how)}
	}
	return contract.Verdict{Bytes: cost, Reason: "memory: within machine.toml's [memory]"}
}

// reclaims is whether in's Available leaves out memory the system takes
// back before its pressure rises, and the pressure reads normal: macOS
// gives its inactive pages apart from Available and raises its pressure
// level once it can't take them back. Where the system gives no inactive
// figure, Linux's MemAvailable among them, Available already counts what
// it takes back, and the floor holds whatever the pressure.
func reclaims(in spec.MemoryReading) bool {
	return in.Inactive != nil && in.Pressure.Word != "" && in.Pressure.Level == spec.PressureLevel(spec.PressureNormal)
}

// pressureSaid is, after a refusal, the pressure the floor held under
// where the system gave inactive pages apart from Available: "" where it
// gave none, or the pressure was not read.
func pressureSaid(in spec.MemoryReading) string {
	if in.Inactive == nil || in.Pressure.Word == "" || in.Pressure.Level < 0 {
		return ""
	}
	return fmt.Sprintf(", and pressure is %s with %s inactive", in.Pressure.Word, size(*in.Inactive))
}

// reservedOf is f's reserved memory, 0 for no count.
func reservedOf(f *contract.Fleet) int64 {
	if f == nil {
		return 0
	}
	return f.Reserved
}

// Disk is the disk guard: the free space of the volume skein's
// agents' folders are on must stay above machine.toml's [disk] available,
// skein's default where it sets none. A reading not taken refuses.
type Disk struct {
	// Limits is [disk], nil for the guard turned off ("0").
	Limits *spec.DiskLimits
	Read   func() spec.DiskReading
}

// Name is "disk".
func (Disk) Name() string { return NameDisk }

// Check refuses a start while the disk is below the floor, naming it.
func (g Disk) Check(_ context.Context, _ contract.Start) contract.Verdict {
	if g.Limits == nil {
		return contract.Verdict{Reason: "[disk] available is 0 in machine.toml, so no disk guard"}
	}
	if g.Read == nil {
		return unreadV("the machine's disk reader is missing")
	}
	floor, set := g.Limits.Available, "machine.toml's"
	if g.Limits.Default {
		set = "skein's default"
	}
	if !floor.OK {
		return unreadV("disk: [disk] available %q is not a size", floor.Text)
	}
	in := g.Read()
	if in.Free == nil {
		return unreadV("disk: the free space of %s could not be read: %s", in.Path, in.Unread)
	}
	if *in.Free < floor.Bytes {
		return refusedV("disk below floor: %s free on %s, under %s floor of %s", size(*in.Free), in.Path, set, floor.Text)
	}
	return contract.Verdict{Reason: fmt.Sprintf("disk: %s free on %s, above %s floor of %s", size(*in.Free), in.Path, set, floor.Text)}
}
