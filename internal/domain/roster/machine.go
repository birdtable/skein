package roster

// machine.toml, the file a person writes: Machine, its tables, their checks
// and the sizes they hold. BuildMachine makes it from the file's Doc; nothing
// here reads a file or asks the machine what it has.

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"code.cloudfoundry.org/bytefmt"
	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Machine is machine.toml: a person writes it, and skein never does (R1).
type Machine struct {
	Cap *int `toml:"cap"`
	// ViewAddr is read and left unused: the address of a page skein no
	// longer serves, kept so a machine.toml that still sets it loads.
	ViewAddr string             `toml:"view_addr"`
	Profiles map[string]Profile `toml:"profiles"`
	// Accounts are the Claude config homes beyond cswap's profiles and the
	// default: ~/.claude-work and the like.
	Accounts MachineAccounts `toml:"accounts"`
	Guards   MachineGuards   `toml:"guards"`
	View     View            `toml:"view"`
	// Memory is the memory guard's thresholds: every key
	// set is a reading that must be taken. nil is no guard.
	Memory *Memory `toml:"memory"`
	// Disk is the disk guard's floor: unlike [memory], the guard
	// is on with no [disk], at DefaultDiskFloor.
	Disk *Disk `toml:"disk"`
	// Jobs are the machine's job slots, as [jobs.<name>].
	Jobs map[string]Job `toml:"jobs"`
	// Pools are slots several jobs share, as [pools.<name>]: one queue
	// for every job a pool names. BuildMachine hands each such job
	// its pool's name and slots.
	Pools map[string]Pool `toml:"pools"`
	// Fleets is [fleets.<project>]: what one project's fleet keeps of this
	// machine, by the name its skein.toml gives.
	Fleets map[string]FleetRoom `toml:"fleets"`
	// Defaults is [defaults]: what every skein agent on this machine gets,
	// limits and denies only. internal/config reads and checks it.
	Defaults map[string]any `toml:"defaults"`
	// Notify is [notify]: where the operator is told what only the fleet
	// knows, and when an agent counts as stalled. nil is nobody told beyond the lead.
	Notify *MachineNotify `toml:"notify"`
	// Git is [git]: how long skein waits on a worktree's git status.
	Git Git `toml:"git"`
	// Floor is [floor]: whether skein writes the runtime's managed file.
	Floor Floor `toml:"floor"`
	// Clones is [clones]: a person's own clone of a repo on this machine,
	// by owner/name, which agents' worktrees hang off in place of a clone
	// in skein's home (#143). A repo it does not name is cloned into the
	// home, as before.
	Clones map[string]string `toml:"clones"`
	// Skein is [skein]: which skein is the one installed on this machine,
	// whose hooks the machine's plugin runs. Unset, it is the skein
	// on PATH.
	Skein Skein `toml:"skein"`
	// HoldAwake is hold_awake: "while-working" keeps a Mac (caffeinate) or a
	// Linux machine (systemd-inhibit) from idle sleep while any skein session
	// on it runs; "" or "off" leaves sleep to the system.
	HoldAwake string `toml:"hold_awake"`
	// Unknown are the keys the file holds that a coming release refuses
	// (goingKeys), and those that skein does not know, outside
	// the security class: read past, and told as warnings by check, so one
	// written for a newer skein does not stop every project here.
	Unknown []keyclass.Unknown `toml:"-"`
	// Forge is [forge]: what skein's shim does with each agent's calls of
	// the forge's program, which every fleet's agents share a quota of
	//.
	Forge Forge `toml:"forge"`
	// Launcher is [launcher]: this machine's launcher, or ssh and its host,
	// which only the machine's owner chooses, never a roster.
	Launcher Launcher `toml:"launcher"`
	// Engine is [engine]: the Engine's start again after it dies.
	Engine Engine `toml:"engine"`
	// Backup is [backup]: where the databases are backed up to.
	Backup Backup `toml:"backup"`
	// Store is [store]: how long the databases keep a session's detail, and
	// how often the Engine sweeps them (store.go).
	Store Store `toml:"store"`
	// Inbox is [inbox]: how long a long note's file is kept once delivered.
	Inbox Inbox `toml:"inbox"`
	// Probes are [[probe]]: commands the Engine runs on a timer, each
	// telling its agent only when it fails (probe.go).
	Probes []Probe `toml:"probe"`
	// Push is [push]: how much a repo's push hook runs here (push.go).
	Push Push `toml:"push"`
}

// Forge is [forge]. Share is how many calls of the forge's program
// an agent makes in an hour before the shim refuses the next, 0 for no
// bound; Cache is how long the forge's program keeps a read's answer, "0"
// for no cache. Unset, each is its default.
type Forge struct {
	Share *int   `toml:"share"`
	Cache string `toml:"cache"`
}

// The [forge] defaults: a share one agent's normal work stays well under
// (500 an hour is a call every 7 s), and a cache a poll loop re-reads from.
const (
	DefaultForgeShare = 500
	DefaultForgeCache = time.Minute
)

// ForgeShare is [forge] share, or DefaultForgeShare where it is unset.
func (c Machine) ForgeShare() int {
	if c.Forge.Share == nil {
		return DefaultForgeShare
	}
	return *c.Forge.Share
}

// ForgeCache is [forge] cache, or DefaultForgeCache where it is unset.
func (c Machine) ForgeCache() time.Duration {
	if c.Forge.Cache == "" {
		return DefaultForgeCache
	}
	d, err := time.ParseDuration(c.Forge.Cache)
	if err != nil {
		return DefaultForgeCache // check refused it; a Machine made by hand keeps the default
	}
	return d
}

// check is what is wrong with [forge], nil for none.
func (f Forge) check() []error {
	var errs []error
	if f.Share != nil && *f.Share < 0 {
		errs = append(errs, fmt.Errorf("forge.share is %d, and a share is 0 (no bound) or more", *f.Share))
	}
	if f.Cache != "" {
		if d, err := time.ParseDuration(f.Cache); err != nil || d < 0 {
			errs = append(errs, fmt.Errorf("forge.cache %q is not a duration such as 60s, or 0 for none", f.Cache))
		}
	}
	return errs
}

// HoldAwake's values.
const (
	AwakeOff     = "off"
	AwakeWorking = "while-working"
)

// Awake is whether hold_awake asks for the machine to be kept awake.
func (c Machine) Awake() bool { return c.HoldAwake == AwakeWorking }

// checkAwake refuses a hold_awake word skein does not know, by name.
func (c Machine) checkAwake() []error {
	if v := c.HoldAwake; v != "" && v != AwakeOff && v != AwakeWorking {
		return []error{fmt.Errorf("hold_awake %q is not one of %s, %s", v, AwakeOff, AwakeWorking)}
	}
	return nil
}

// Skein is [skein].
type Skein struct {
	// Path is the installed skein's absolute path.
	Path string `toml:"path"`
}

// Git is [git].
type Git struct {
	// StatusTimeout is how long one git status of a worktree may take
	// before it is tried once more, and then unread. Default 10s,
	// and read as at most MaxStatusTimeout.
	StatusTimeout string `toml:"status_timeout"`
	// FetchTimeout is how long one fetch of a remote may take before it is
	// tried once more, and then unread. Default 15s.
	FetchTimeout string `toml:"fetch_timeout"`
}

// FetchTimeoutDur is [git] fetch_timeout, 0 when unset: gitread's default.
func (g Git) FetchTimeoutDur() time.Duration {
	d, err := time.ParseDuration(g.FetchTimeout)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

// MaxStatusTimeout is the longest [git] status_timeout a status read takes:
// gitread runs git status through gitrun, which ends any run past 10
// seconds, so a longer value is read as this, and check says so.
const MaxStatusTimeout = 10 * time.Second

// Timeout is [git] status_timeout, 0 when unset: gitread's own default.
func (g Git) Timeout() time.Duration {
	d, err := time.ParseDuration(g.StatusTimeout)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

// Memory is [memory]. Sizes are bytes as ParseSize reads them.
type Memory struct {
	Pressure  string `toml:"pressure"`  // refuse at this or worse: normal, warn, critical
	SwapUsed  string `toml:"swap_used"` // refuse while swap in use is above this
	Available string `toml:"available"` // the floor what is available must stay above; on macOS, under normal pressure, the inactive pages beside it let a start past it
	PerStart  string `toml:"per_start"` // what one new session is taken to need

	// The rule a cap and a floor are derived by where machine.toml names
	// neither; each unset is skein's default.
	PerAgent      string  `toml:"per_agent"`       // memory an agent is given above the floor; default 700M
	FloorFraction float64 `toml:"floor_fraction"`  // share of memory kept free; default 0.1
	FloorMin      string  `toml:"floor_min"`       // the least memory kept free; default 2G
	AgentsPerCore int     `toml:"agents_per_core"` // agents a core carries; default 2
}

// checkRule is what is wrong with the derive rule's keys.
func (m *Memory) checkRule() []error {
	var errs []error
	if m.FloorFraction < 0 || m.FloorFraction >= 1 {
		errs = append(errs, fmt.Errorf("memory.floor_fraction %v is not between 0 and 1", m.FloorFraction))
	}
	if m.AgentsPerCore < 0 {
		errs = append(errs, fmt.Errorf("memory.agents_per_core %d is below 0", m.AgentsPerCore))
	}
	return errs
}

// DeriveRule is m's numbers for the derived cap and floor, nil for no
// [memory]; a field it leaves unset is the default (spec.DeriveRule).
func (m *Memory) DeriveRule() spec.DeriveRule {
	if m == nil {
		return spec.DeriveRule{}
	}
	per, _ := ParseSize(m.PerAgent)   //nolint:errcheck // check refused one that does not read
	least, _ := ParseSize(m.FloorMin) //nolint:errcheck // as above
	return spec.DeriveRule{PerAgent: per, FloorFraction: m.FloorFraction, FloorMin: least, AgentsPerCore: m.AgentsPerCore}
}

// Pressures are [memory] pressure's values, mildest first.
var Pressures = []string{PressureNormal, "warn", "critical"} //nolint:gochecknoglobals // a constant set

// PressureNormal is the mildest pressure, in both vocabularies: the OS
// reader's.
const PressureNormal = spec.PressureNormal

// Limits is m as the memory guard is handed it, nil for no [memory].
func (m *Memory) Limits() *spec.MemoryLimits {
	if m == nil {
		return nil
	}
	return &spec.MemoryLimits{Pressure: spec.PressureOf(m.Pressure), SwapUsed: size(m.SwapUsed), Available: size(m.Available), PerStart: size(m.PerStart)}
}

func size(s string) spec.Size {
	n, err := ParseSize(s)
	return spec.Size{Text: s, Bytes: n, OK: err == nil}
}

// Disk is [disk]: the free space the volume of skein's agents' folders must
// keep after a start. Available "0" turns the guard off.
type Disk struct {
	Available string `toml:"available"`
	// ScratchDays is how many days an agent's scratch is kept untouched
	// before skein prune takes it; unset is DefaultScratchDays.
	ScratchDays *int `toml:"scratch_days"`
	// StoreGrowth is the growth a day past which doctor warns of a
	// database (StoreGrowth, below); unset is DefaultStoreGrowth.
	StoreGrowth string `toml:"store_growth"`
	// Watch lists folders doctor measures and says, which skein never
	// cleans: the caches that fill this machine's disk. Each is an
	// absolute path.
	Watch []string `toml:"watch"`
	// PruneEvery is how often the Engine prunes every project's agents'
	// folders, as skein prune does; unset is DefaultPruneEvery.
	PruneEvery string `toml:"prune_every"`
	// PruneFloorEvery is how often it prunes again while the disk is below
	// available, where a start or a job waits; unset is
	// DefaultPruneFloorEvery. A start or a job that begins to wait there has
	// it prune in that round, whatever this says.
	PruneFloorEvery string `toml:"prune_floor_every"`
}

// DefaultScratchDays is [disk] scratch_days unset.
const DefaultScratchDays = 7

// DefaultPruneEvery and DefaultPruneFloorEvery are [disk] prune_every and
// prune_floor_every unset.
const (
	DefaultPruneEvery      = 24 * time.Hour
	DefaultPruneFloorEvery = time.Hour
)

// PruneTimes are [disk] prune_every and prune_floor_every, each its default
// where unset or not a time (check says which).
func (c Machine) PruneTimes() (every, onFloor time.Duration) {
	every, onFloor = DefaultPruneEvery, DefaultPruneFloorEvery
	if c.Disk == nil {
		return every, onFloor
	}
	if d, err := time.ParseDuration(c.Disk.PruneEvery); err == nil && d > 0 {
		every = d
	}
	if d, err := time.ParseDuration(c.Disk.PruneFloorEvery); err == nil && d > 0 {
		onFloor = d
	}
	return every, onFloor
}

// ScratchAfter is how long scratch is kept untouched: [disk] scratch_days,
// or DefaultScratchDays.
func (c Machine) ScratchAfter() time.Duration {
	days := DefaultScratchDays
	if c.Disk != nil && c.Disk.ScratchDays != nil {
		days = *c.Disk.ScratchDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// check is what is wrong with [disk], nil for none.
func (d *Disk) check() []error {
	if d == nil {
		return nil
	}
	var errs []error
	if _, err := ParseSize(d.Available); d.Available != "" && err != nil {
		errs = append(errs, fmt.Errorf("disk.available: %w", err))
	}
	if n := d.ScratchDays; n != nil && *n < 1 {
		errs = append(errs, fmt.Errorf("disk.scratch_days is %d, and scratch is kept at least 1 day", *n))
	}
	if _, err := ParseSize(d.StoreGrowth); d.StoreGrowth != "" && err != nil {
		errs = append(errs, fmt.Errorf("disk.store_growth: %w", err))
	}
	for _, w := range d.Watch {
		if !filepath.IsAbs(w) {
			errs = append(errs, fmt.Errorf("disk.watch %q is not an absolute path", w))
		}
	}
	for k, v := range map[string]string{"prune_every": d.PruneEvery, "prune_floor_every": d.PruneFloorEvery} {
		if dur, err := time.ParseDuration(v); v != "" && (err != nil || dur <= 0) {
			errs = append(errs, fmt.Errorf("disk.%s %q is not a time like 24h", k, v))
		}
	}
	return errs
}

// DefaultDiskFloor is [disk] available unset: the operator's number.
const DefaultDiskFloor = "20G"

// DiskLimits is [disk] as the disk guard is handed it: DefaultDiskFloor
// where machine.toml sets none, and nil where it sets "0".
func (c Machine) DiskLimits() *spec.DiskLimits {
	text := DefaultDiskFloor
	if c.Disk != nil && c.Disk.Available != "" {
		text = c.Disk.Available
	}
	s := size(text)
	if s.OK && s.Bytes == 0 {
		return nil
	}
	return &spec.DiskLimits{Available: s, Default: c.Disk == nil || c.Disk.Available == ""}
}

// FleetRoom is one [fleets.<project>]. Floor is how many of the cap's places
// the fleet keeps while other fleets take theirs (guard.Places), 0 for none.
type FleetRoom struct {
	Floor int `toml:"floor"`
}

// checkFleets is what is wrong with [fleets]: a floor under 0, and floors
// that add up to more places than cap has.
func (c Machine) checkFleets() []error {
	var errs []error
	sum := 0
	for _, name := range slices.Sorted(maps.Keys(c.Fleets)) {
		f := c.Fleets[name].Floor
		if f < 0 {
			errs = append(errs, fmt.Errorf("fleets.%s: floor is %d, and a floor is 0 (none) or more", name, f))
			continue
		}
		sum += f
	}
	if c.Cap != nil && sum > *c.Cap {
		errs = append(errs, fmt.Errorf("fleets: the floors add up to %d, and cap is %d", sum, *c.Cap))
	}
	return errs
}

// Floors is each fleet's floor above 0, by project.
func (c Machine) Floors() map[string]int {
	floors := map[string]int{}
	for name, f := range c.Fleets {
		if f.Floor > 0 {
			floors[name] = f.Floor
		}
	}
	return floors
}

// Sharing is what the machine's guard shares starts by: cap or, with floors
// written and no cap, the one derive makes of its cores and memory, and the
// floors.
func (c Machine) Sharing(derive func(spec.DeriveRule) spec.Derived) spec.Sharing {
	places, unread := c.places(derive)
	return spec.Sharing{Cap: places, Floors: c.Floors(), Unread: unread}
}

func (c Machine) places(derive func(spec.DeriveRule) spec.Derived) (*int, string) {
	if c.Cap != nil || len(c.Floors()) == 0 {
		return c.Cap, ""
	}
	d := derive(c.Memory.DeriveRule())
	return d.Cap, d.Unread
}

// FloorsFit refuses floors that add up to more than the cap derive makes. A written
// cap is held to them as the file is read.
func (c Machine) FloorsFit(derive func(spec.DeriveRule) spec.Derived) error {
	if c.Cap != nil {
		return nil
	}
	places, unread := c.places(derive)
	if unread != "" {
		return fmt.Errorf("machine.toml: fleets: the floors could not be checked, with no cap key and none derived: %s", unread)
	}
	sum := 0
	for _, f := range c.Floors() {
		sum += f
	}
	if places != nil && sum > *places {
		return fmt.Errorf("machine.toml: fleets: the floors add up to %d, and the cap derived from this machine is %d: lower them, or write a cap", sum, *places)
	}
	return nil
}

// MachineAccounts is [accounts].
type MachineAccounts struct {
	Homes []Home `toml:"homes"`
	// Scoped is [accounts.scoped]: a model, as the config writes it, to the
	// name of its plan's own weekly window, as the switcher reads it (G-632).
	// One window may be named for several models. nil weighs no model's
	// window.
	Scoped map[string]string `toml:"scoped"`
	// ApproveMoves is whether a start approves, in the config home it starts
	// in, the moves between the accounts the home has known, so a switch of
	// account holds no session at Claude's account dialog. It consents to
	// sharing a session's history across those accounts, so unset is off and
	// the dialog is a person's.
	ApproveMoves *bool `toml:"approve_moves"`
	// Relink is whether a running session that runs with Remote Control is
	// linked to it again, once, after the machine's account moved. Unset is
	// on; false leaves each session as the switch left it.
	Relink *bool `toml:"relink"`
}

// Relinks is whether [accounts] relink is on: unset is on.
func (a MachineAccounts) Relinks() bool { return a.Relink == nil || *a.Relink }

// ApprovesMoves is whether [accounts] approve_moves is on: unset is off.
func (a MachineAccounts) ApprovesMoves() bool { return a.ApproveMoves != nil && *a.ApproveMoves }

// Home is one [[accounts.homes]]: a config home, its label, and the cswap
// account it runs on where it is one.
type Home struct {
	Label   string `toml:"label"`
	Dir     string `toml:"dir"`
	Account string `toml:"account"`
}

// MachineGuards is [guards]: a guard a person turned off, or set its own line.
// Unset is on, with the reserve at 95%.
type MachineGuards struct {
	// Account is R4's account guard.
	Account *bool `toml:"account"`
	// AccountReserve is the share of a window, in percent, at which every
	// account is full and the account guard queues a start.
	// cswap's own switch line, which skein only reads, decides when to
	// move to another account, not this. Unset is 95.
	AccountReserve *float64 `toml:"account_reserve"`
	// ScratchWarnBytes and ScratchWarnFiles are the size past which doctor
	// reports an agent's scratch folder (G-491), which
	// internal/facts/roster/read reads with their lines and checks; held
	// here so the strict decode takes them.
	ScratchWarnBytes *int64 `toml:"scratch_warn_bytes"`
	ScratchWarnFiles *int64 `toml:"scratch_warn_files"`
	// GUI is the GUI guard's rule (gui.go); unset holds nothing.
	GUI *GUI `toml:"gui"`
}

// AccountGuard is whether the account guard is on: unset is on.
func (g MachineGuards) AccountGuard() bool { return g.Account == nil || *g.Account }

// View is [view].
type View struct {
	// Hosts are the names the view answers to beyond loopback's and any
	// *.ts.net: a *.ts.net name tailscale serve forwards needs no entry
	// and no header.
	Hosts []string `toml:"hosts"`
}

// Profile is one [profiles.x]: a machine to plan for.
type Profile struct {
	RAM      string  `toml:"ram"`     // "64G", or "auto" for this machine's
	Cores    *int    `toml:"cores"`   // unset is this machine's
	Reserve  string  `toml:"reserve"` // for the OS and everything not in a skein tree
	Headroom float64 `toml:"headroom"`
	Swap     string  `toml:"swap"` // none or some
}

// check is what is wrong with the file's tables, nil for nothing.
func (c Machine) check() error {
	var errs []error
	errs = append(errs, c.Memory.check()...)
	errs = append(errs, c.Disk.check()...)
	errs = append(errs, c.Forge.check()...)
	errs = append(errs, c.Engine.check()...)
	errs = append(errs, c.Push.check()...)
	errs = append(errs, c.Backup.check()...)
	errs = append(errs, c.checkStore()...)
	if n := c.Notify; n != nil {
		errs = append(errs, n.check()...)
	}
	errs = append(errs, c.checkAwake()...)
	errs = append(errs, c.Guards.GUI.check()...)
	errs = append(errs, c.Accounts.checkScoped()...)
	if t := c.Guards.AccountReserve; t != nil && (*t <= 0 || *t > 100) {
		errs = append(errs, fmt.Errorf("guards.account_reserve is %g, and a share of a window is above 0 and at most 100", *t))
	}
	errs = append(errs, c.checkClones()...)
	if v := c.Git.StatusTimeout; v != "" {
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("git.status_timeout %q is not a time like 15s", v))
		}
	}
	if v := c.Git.FetchTimeout; v != "" {
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("git.fetch_timeout %q is not a time like 15s", v))
		}
	}
	errs = append(errs, c.checkJobs()...)
	errs = append(errs, c.checkProbes()...)
	errs = append(errs, c.checkFleets()...)
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

// check is what is wrong with [memory], nil for none written.
func (m *Memory) check() []error {
	if m == nil {
		return nil
	}
	var errs []error
	errs = append(errs, m.checkRule()...)
	if m.Pressure != "" && !slices.Contains(Pressures, m.Pressure) {
		errs = append(errs, fmt.Errorf("memory.pressure %q is not one of %s", m.Pressure, strings.Join(Pressures, ", ")))
	}
	for k, v := range map[string]string{"swap_used": m.SwapUsed, "available": m.Available, "per_start": m.PerStart, "per_agent": m.PerAgent, "floor_min": m.FloorMin} {
		if _, err := ParseSize(v); v != "" && err != nil {
			errs = append(errs, fmt.Errorf("memory.%s: %w", k, err))
		}
	}
	return errs
}

// checkScoped is what is wrong with [accounts.scoped]: an empty name.
func (a MachineAccounts) checkScoped() []error {
	var errs []error
	for _, model := range slices.Sorted(maps.Keys(a.Scoped)) {
		switch {
		case strings.TrimSpace(model) == "":
			errs = append(errs, errors.New("accounts.scoped: a model's name is empty; the key is the model as the config writes it"))
		case strings.TrimSpace(a.Scoped[model]) == "":
			errs = append(errs, fmt.Errorf("accounts.scoped.%q: the window's name is empty; the value is the window as the switcher names it", model))
		}
	}
	return errs
}

// checkClones is what is wrong with [clones]: a key that is no repo, or a
// folder that is neither absolute nor from ~/.
func (c Machine) checkClones() []error {
	var errs []error
	for _, repo := range slices.Sorted(maps.Keys(c.Clones)) {
		owner, name, ok := strings.Cut(repo, "/")
		p := c.Clones[repo]
		switch {
		case !ok || owner == "" || name == "" || strings.Contains(name, "/") || strings.Contains(repo, ".."):
			errs = append(errs, fmt.Errorf("clones: %q is not a repo as owner/name", repo))
		case p != "~" && !strings.HasPrefix(p, "~/") && !filepath.IsAbs(p):
			errs = append(errs, fmt.Errorf("clones.%q: %q is not a folder's absolute path or one from ~/", repo, p))
		}
	}
	return errs
}

// ParseSize is "64G", "512M", "12GB", "64GiB" or a plain byte count, in
// bytes. Each unit is a power of 1024, as skein has always read it:
// bytefmt's ToBytes reads G, GB and GiB alike (A-18), where a parser that
// read 64G as 64e9 would shrink every memory budget by 7%. A space between
// the number and its unit is taken, and a bare number is bytes.
func ParseSize(s string) (int64, error) {
	bad := fmt.Errorf("%q is not a size like 64G or 512M", s)
	t := strings.Join(strings.Fields(s), "")
	if v, err := strconv.ParseFloat(t, 64); err == nil {
		if !(v >= 0 && v < math.MaxInt64) { // NaN fails both

			return 0, bad
		}
		return int64(v), nil
	}
	b, err := bytefmt.ToBytes(t)
	if err != nil || b > math.MaxInt64 {
		return 0, bad
	}
	return int64(b), nil
}

// LauncherSSH is the launcher only machine.toml chooses: ssh, to a machine
// of the person's own. It is opt-in, never a default, and skein never
// listens (the operator, 6 Dec, #188).
const LauncherSSH = "ssh"

// Launcher is [launcher]: this machine's own launcher, over the roster's
// (launcher.go), or kind = "ssh" and the host ssh reaches, as the person's
// own ssh config names it, which a roster never sets.
type Launcher struct {
	Kind string `toml:"kind"`
	Host string `toml:"host"`
}

// SSH is the host the ssh launcher reaches, and whether the machine chose
// it.
func (l Launcher) SSH() (string, bool) { return l.Host, l.Kind == LauncherSSH }

// Floor is [floor], the policy floor's managed file.
// Write lets setup write it at the runtime's admin location,
// where the person running skein may already write (operator, 6 Dec: "build
// the managed-settings writer OFF by default, turned on per machine by a
// machine.toml key. Without the key, skein reports what it would write and
// where."). False or missing writes nothing. Only the person who owns
// machine.toml sets it; skein never writes it.
type Floor struct {
	Write bool `toml:"write"`
}

// WritesFloor is [floor] write.
func (c Machine) WritesFloor() bool { return c.Floor.Write }

// [disk] store_growth: how fast a database of skein's may grow before
// doctor warns of it (#747).

// Watch is the folders [disk] watch lists, none where it is unset.
func (c Machine) Watch() []string {
	if c.Disk == nil {
		return nil
	}
	return c.Disk.Watch
}

// DefaultStoreGrowth is [disk] store_growth unset: a database that grows
// more than this a day is one whose old rows are not swept, or a fleet
// writing far more than it should.
const DefaultStoreGrowth = "1G"

// StoreGrowth is the bytes a day past which doctor warns of a database's
// growth: [disk] store_growth, or DefaultStoreGrowth, and 0 where it is
// "0", which turns the warning off. A value check refuses reads as the
// default here.
func (c Machine) StoreGrowth() int64 {
	text := DefaultStoreGrowth
	if c.Disk != nil && c.Disk.StoreGrowth != "" {
		text = c.Disk.StoreGrowth
	}
	n, err := ParseSize(text)
	if err != nil { // check refuses it; a file read past that keeps the default
		n, _ = ParseSize(DefaultStoreGrowth) //nolint:errcheck // the default is a size
	}
	return n
}
