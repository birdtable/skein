// Package machine reads what the operating system says about the machine:
// its memory, its cores, swap in use and memory pressure,
// and machine.toml, a person's file of the machine's cap and capacity
// profiles. It only reads, and runs no program.
package machine

// machine.toml, the file a person writes: Config, its tables, their checks
// and the sizes they hold. What the OS says is reader.go's (#762).

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"code.cloudfoundry.org/bytefmt"
	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// Config is machine.toml: a person writes it, and skein never does (R1).
type Config struct {
	Cap *int `toml:"cap"`
	// ViewAddr is read and left unused: the address of a page skein no
	// longer serves, kept so a machine.toml that still sets it loads.
	ViewAddr string             `toml:"view_addr"`
	Profiles map[string]Profile `toml:"profiles"`
	// Accounts are the Claude config homes beyond cswap's profiles and the
	// default: ~/.claude-work and the like.
	Accounts Accounts `toml:"accounts"`
	Guards   Guards   `toml:"guards"`
	View     View     `toml:"view"`
	// Memory is the memory guard's thresholds: every key
	// set is a reading that must be taken. nil is no guard.
	Memory *Memory `toml:"memory"`
	// Disk is the disk guard's floor: unlike [memory], the guard
	// is on with no [disk], at DefaultDiskFloor.
	Disk *Disk `toml:"disk"`
	// Jobs are the machine's job slots, as [jobs.<name>].
	Jobs map[string]Job `toml:"jobs"`
	// Pools are slots several jobs share, as [pools.<name>]: one queue
	// for every job a pool names. ParseConfig hands each such job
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
	Notify *Notify `toml:"notify"`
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
	// Launcher is [launcher]: the ssh launcher and the host it reaches,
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
func (c Config) ForgeShare() int {
	if c.Forge.Share == nil {
		return DefaultForgeShare
	}
	return *c.Forge.Share
}

// ForgeCache is [forge] cache, or DefaultForgeCache where it is unset.
func (c Config) ForgeCache() time.Duration {
	if c.Forge.Cache == "" {
		return DefaultForgeCache
	}
	d, err := time.ParseDuration(c.Forge.Cache)
	if err != nil {
		return DefaultForgeCache // check refused it; a Config made by hand keeps the default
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
func (c Config) Awake() bool { return c.HoldAwake == AwakeWorking }

// checkAwake refuses a hold_awake word skein does not know, by name.
func (c Config) checkAwake() []error {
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

// Notify is [notify].
type Notify struct {
	// Ntfy is a topic URL on an ntfy server the person runs, reached over
	// the tailnet: https://box.example.com/skein behind tailscale serve.
	Ntfy string `toml:"ntfy"`
	// StallAfter is how long an instruction may go with no tool step, or a
	// working step with no event, before it is stalled. Default 15m.
	StallAfter string `toml:"stall_after"`
	// WaitAfter is how long an agent may wait on a person before the
	// operator is pushed. Default 10m.
	WaitAfter string `toml:"wait_after"`
	// HeldAfter is how long a note may wait in an agent's inbox before its
	// sender and its lead are told it has not arrived. Default 5m.
	HeldAfter string `toml:"held_after"`
	// TurnRetryGap is how long after a turn the runtime ended on an API
	// error, not the account's limit, before skein continues it. Default 2m.
	TurnRetryGap string `toml:"turn_retry_gap"`
	// TurnRetries is how many failed turns in a row skein continues before
	// the agent's lead is told instead; 0 continues none. Default 3.
	TurnRetries *int `toml:"turn_retries"`
	// QuietAfter is how long an agent may sit idle at its prompt while it
	// holds live work, an open ticket or unsaved work in its folder, before
	// its lead is told. Default 30m.
	QuietAfter string `toml:"quiet_after"`
	// LimitResumeAfter is how long after the reset of the account's limit
	// that ended an agent's turn before skein continues it. Default 5m.
	LimitResumeAfter string `toml:"limit_resume_after"`
}

// The defaults of [notify]'s turn_retry_gap and turn_retries.
const (
	DefaultTurnRetryGap = 2 * time.Minute
	DefaultTurnRetries  = 3
)

// DefaultQuietAfter is [notify] quiet_after unset.
const DefaultQuietAfter = 30 * time.Minute

// DefaultLimitResumeAfter is [notify] limit_resume_after unset.
const DefaultLimitResumeAfter = 5 * time.Minute

// ResumeAfterDuration is [notify] limit_resume_after,
// DefaultLimitResumeAfter when unset.
func (n *Notify) ResumeAfterDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.LimitResumeAfter); err == nil && d > 0 {
			return d
		}
	}
	return DefaultLimitResumeAfter
}

// QuietDuration is [notify] quiet_after, DefaultQuietAfter when unset.
func (n *Notify) QuietDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.QuietAfter); err == nil && d > 0 {
			return d
		}
	}
	return DefaultQuietAfter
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
	per, _ := ParseSize(m.PerAgent)
	least, _ := ParseSize(m.FloorMin)
	return spec.DeriveRule{PerAgent: per, FloorFraction: m.FloorFraction, FloorMin: least, AgentsPerCore: m.AgentsPerCore}
}

// Pressures are [memory] pressure's values, mildest first.
var Pressures = []string{PressureNormal, "warn", "critical"}

// PressureNormal is the mildest pressure, in both vocabularies: the OS
// reader's.
const PressureNormal = osmachine.PressureNormal

// Limits is m as the memory guard is handed it, nil for no [memory].
func (m *Memory) Limits() *spec.MemoryLimits {
	if m == nil {
		return nil
	}
	return &spec.MemoryLimits{Pressure: osmachine.Pressure(m.Pressure), SwapUsed: size(m.SwapUsed), Available: size(m.Available), PerStart: size(m.PerStart)}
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
	// folders, as skein prune --apply does; unset is DefaultPruneEvery.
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
func (c Config) PruneTimes() (every, onFloor time.Duration) {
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
func (c Config) ScratchAfter() time.Duration {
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
func (c Config) DiskLimits() *spec.DiskLimits {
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

// Job is one [jobs.<name>]: how many may run at once, machine-wide, and the
// commands, in Claude's permission-rule form, that need a slot. With
// no commands, only skein job <name> -- … takes a slot, as make check takes
// [jobs.check]'s, and the hook sends nothing to it.
type Job struct {
	Slots    int      `toml:"slots"`
	Commands []string `toml:"commands"`
	// First are the kinds or agents whose runs go ahead of every other
	// waiting for the slot; unset is ["e2e"], the proof of record.
	First []string `toml:"first"`
	// Except are permission-rule patterns, as Commands are, that this job
	// leaves out: a command one matches takes no slot of this job, though a
	// command pattern does. Unset, nothing is left out.
	Except []string `toml:"except"`
	// Examples are command lines as an agent types them ("npm run
	// gates:fast", "make race") that check and doctor test every job's
	// commands and except against, to show what each catches: skein reads
	// no tool's file for them. Unset, nothing is listed.
	Examples []string `toml:"examples"`
	// StallAfter is how long a holder's run may use no CPU time before skein
	// job, the stall and wait round and the holder's lead read it as stalled. Unset is
	// DefaultStallAfter.
	StallAfter string `toml:"stall_after"`
	// Cores is how many cores one run of this job may use: skein job hands
	// it to the run as SKEIN_CORES (spec.EnvCores) alone, so a slot is a
	// count of cores and not a count of runs that each take the whole
	// machine; Env says what a tool takes from it. Unset (0) leaves the run
	// its own choice, with no SKEIN_CORES. CoreErrors holds slots x cores
	// under the machine's cores less JobCoreReserve.
	Cores int `toml:"cores"`
	// Env is what a run of this job has set in its environment beside
	// SKEIN_CORES, each value's ${NAME} read from the environment the run
	// is given, so GOMAXPROCS = "${SKEIN_CORES}" keeps go to the job's
	// cores. skein sets no tool's variable of its own. Unset, nothing.
	Env map[string]string `toml:"env"`
	// Own are the commands, as Commands are, that take a slot themselves,
	// through a skein job of their own: one needs no wrapper from any job,
	// and wrapped it would hold a slot while it waits for another, so the
	// hook lets it through bare and refuses it wrapped. Unset, none does.
	Own []string `toml:"own"`
	// Quick are the commands, as Commands are, that skein job runs at once
	// and with no slot, beside whatever holds them: seconds of CPU, for
	// which a queue costs minutes. QuickExcept are those of them that wait
	// for a slot all the same. Unset, every run waits.
	Quick       []string `toml:"quick"`
	QuickExcept []string `toml:"quick_except"`
	// QuickPackages is Quick as it was, read until v0.7 where Quick is unset
	// (goingKeys says so): the most packages a go test run may name and
	// still take no slot.
	QuickPackages int `toml:"quick_packages"`
	// Shell runs every command of this job through the caller's $SHELL,
	// interactive, so the functions and aliases its startup files define
	// apply, as they do where the command is typed (skein job --shell
	// does it for one run). Unset, the command's program runs itself.
	Shell bool `toml:"shell"`
	// SignalsOutside lets this job's commands signal any process of the
	// user's, for one that has to (a restart, a deploy). Unset, a command
	// can signal only what its own run started (spec.SignalBlock).
	SignalsOutside bool `toml:"signals_outside"`
	// Pool is the [pools.<name>] that holds this job's slots, "" for a job
	// with slots of its own. ParseConfig sets it, and Slots to the
	// pool's; machine.toml leaves slots unset on a pooled job.
	Pool string `toml:"-"`
	// Proves are the tiers a run of this job proves of the tree it ran on,
	// each with the permission-rule patterns, as Commands are, of the
	// commands that count: a run of one that exits 0 on a clean worktree is
	// that tier's proof of its tree (skein proven --tier), and a second run
	// of the same command on a proven tree does not run. Unset, no run of
	// the job proves anything.
	Proves map[string][]string `toml:"proves"`
}

// DefaultStallAfter is a job's stall_after when machine.toml leaves it unset.
const DefaultStallAfter = 30 * time.Minute

// Stall is the job's stall_after, DefaultStallAfter when unset or not a time
// (checkJobs says which).
func (j Job) Stall() time.Duration {
	if d, err := time.ParseDuration(j.StallAfter); err == nil && d > 0 {
		return d
	}
	return DefaultStallAfter
}

// Queue is the name of the slots and the queue the job named name waits
// in: its pool's, or its own.
func (j Job) Queue(name string) string {
	if j.Pool != "" {
		return j.Pool
	}
	return name
}

// Pool is one [pools.<name>]: how many runs of its jobs may run at once,
// together, machine-wide, and the jobs that share them, in one queue
// .
type Pool struct {
	Slots int      `toml:"slots"`
	Jobs  []string `toml:"jobs"`
}

// FleetRoom is one [fleets.<project>]. Floor is how many of the cap's places
// the fleet keeps while other fleets take theirs (guard.Places), 0 for none.
type FleetRoom struct {
	Floor int `toml:"floor"`
}

// checkFleets is what is wrong with [fleets]: a floor under 0, and floors
// that add up to more places than cap has.
func (c Config) checkFleets() []error {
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
func (c Config) Floors() map[string]int {
	floors := map[string]int{}
	for name, f := range c.Fleets {
		if f.Floor > 0 {
			floors[name] = f.Floor
		}
	}
	return floors
}

// Sharing is what the machine's guard shares starts by: cap or, with floors
// written and no cap, the one derived from its cores and memory, and the floors.
func (c Config) Sharing() spec.Sharing {
	places, unread := c.places(osmachine.Derive)
	return spec.Sharing{Cap: places, Floors: c.Floors(), Unread: unread}
}

func (c Config) places(derive func(spec.DeriveRule) spec.Derived) (*int, string) {
	if c.Cap != nil || len(c.Floors()) == 0 {
		return c.Cap, ""
	}
	d := derive(c.Memory.DeriveRule())
	return d.Cap, d.Unread
}

// FloorsFit refuses floors that add up to more than a derived cap. A written
// cap is held to them as the file is read.
func (c Config) FloorsFit() error { return c.floorsFit(osmachine.Derive) }

func (c Config) floorsFit(derive func(spec.DeriveRule) spec.Derived) error {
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

// Accounts is [accounts].
type Accounts struct {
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
func (a Accounts) Relinks() bool { return a.Relink == nil || *a.Relink }

// ApprovesMoves is whether [accounts] approve_moves is on: unset is off.
func (a Accounts) ApprovesMoves() bool { return a.ApproveMoves != nil && *a.ApproveMoves }

// Home is one [[accounts.homes]]: a config home, its label, and the cswap
// account it runs on where it is one.
type Home struct {
	Label   string `toml:"label"`
	Dir     string `toml:"dir"`
	Account string `toml:"account"`
}

// Guards is [guards]: a guard a person turned off, or set its own line.
// Unset is on, with the reserve at 95%.
type Guards struct {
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
func (g Guards) AccountGuard() bool { return g.Account == nil || *g.Account }

// View is [view].
type View struct {
	// Hosts are the names the view answers to beyond loopback's and any
	// *.ts.net: a *.ts.net name tailscale serve forwards needs no entry
	// and no header.
	Hosts []string `toml:"hosts"`
}

// MaxConfig is the most read of machine.toml: a person's file of a few
// dozen lines.
const MaxConfig = 1 << 20

// Profile is one [profiles.x]: a machine to plan for.
type Profile struct {
	RAM      string  `toml:"ram"`     // "64G", or "auto" for this machine's
	Cores    *int    `toml:"cores"`   // unset is this machine's
	Reserve  string  `toml:"reserve"` // for the OS and everything not in a skein tree
	Headroom float64 `toml:"headroom"`
	Swap     string  `toml:"swap"` // none or some
}

// ConfigPath is machine.toml in skein's config folder d.Config,
// ${XDG_CONFIG_HOME:-~/.config}/skein as internal/adapters/dirs reads it
// , and an error where no config folder is known.
func ConfigPath(d paths.Dirs) (string, error) {
	if d.Config == "" {
		return "", errNoConfigDir
	}
	return filepath.Join(d.Config, "machine.toml"), nil
}

// errNoConfigDir is a Dirs with no config folder: the home and
// XDG_CONFIG_HOME were not read.
var errNoConfigDir = errors.New("skein's config folder is not known")

// ErrNoConfig is a machine with no machine.toml: read, and none written
// (spec.ErrNoMachineFile, the one error).
var ErrNoConfig = spec.ErrNoMachineFile

// ReadConfig reads machine.toml from path. A key it does not know is an
// error, as skein.toml's are: a typo read as the default is the failure
// the check exists to rule out. What it read is kept while the file and its
// folder stand (keepConfig), and handed back without a second read.
func ReadConfig(path string) (Config, error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, ErrNoConfig
	}
	if err != nil {
		return Config{}, err
	}
	if st.Size() > MaxConfig {
		return Config{}, fmt.Errorf("%s: %d bytes, more than the %d this reader takes", path, st.Size(), MaxConfig)
	}
	if c, ok := keptConfigAt(path, st); ok {
		return c, nil
	}
	began := time.Now()
	b, err := ReadTrusted(path, MaxConfig)
	if err != nil {
		return Config{}, err
	}
	c, err := ParseConfig(path, b)
	if err == nil {
		keepConfig(path, st, began, c)
	}
	return c, err
}

// keyPaths are the whole path of each key in machine.toml, by where each
// of its parts starts: line, then column.
type keyPaths map[[2]int][]string

// keyAt is the whole path of the key e points at. go-toml's own leaves out
// an inline table's key (jobs.slotz for jobs.heavy.slotz), so the path read
// from the file is taken where the two end in one key. formation's walk does
// the same for skein.toml; this reader is a layer below it.
func (p keyPaths) keyAt(e *toml.DecodeError) []string {
	k := e.Key()
	row, col := e.Position()
	path, ok := p[[2]int{row, col}]
	if !ok || len(k) == 0 || path[len(path)-1] != k[len(k)-1] {
		return k
	}
	return path
}

// readKeyPaths walks b's tables, keys and inline tables. A file go-toml
// decoded parses here, so the walk has no error of its own.
func readKeyPaths(b []byte) keyPaths {
	out := keyPaths{}
	var p unstable.Parser
	p.Reset(b)
	var walk func(under []string, kv *unstable.Node)
	walk = func(under []string, kv *unstable.Node) {
		path := slices.Clone(under)
		for it := kv.Key(); it.Next(); {
			n := it.Node()
			path = append(path, string(n.Data))
			at := p.Shape(n.Raw).Start
			out[[2]int{at.Line, at.Column}] = slices.Clone(path)
		}
		if v := kv.Value(); v != nil && v.Kind == unstable.InlineTable {
			for it := v.Children(); it.Next(); {
				if c := it.Node(); c.Kind == unstable.KeyValue {
					walk(path, c)
				}
			}
		}
	}
	var table []string
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = nil
			for it := e.Key(); it.Next(); {
				table = append(table, string(it.Node().Data))
			}
		case unstable.KeyValue:
			walk(table, e)
		default: // a comment or a value: no table and no key of its own
		}
	}
	return out
}

// ParseConfig is machine.toml's bytes, read and checked. path is for the
// errors only.
func ParseConfig(path string, b []byte) (Config, error) {
	var c Config
	// A key skein does not know is refused with its line in the security
	// class (locked, [guards], [accounts]), as skein.toml's are, and any
	// other is a warning, read past; [defaults] is a map, whose keys
	// config checks.
	err := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&c)
	var de *toml.DecodeError
	if missing, ok := errors.AsType[*toml.StrictMissingError](err); ok {
		var errs []error
		var unknown []keyclass.Unknown
		paths := readKeyPaths(b)
		for _, e := range missing.Errors {
			k := paths.keyAt(&e)
			row, _ := e.Position()
			if strings.Join(k, ".") == "guards.account_threshold" {
				errs = append(errs, fmt.Errorf("%s:%d: guards.account_threshold was removed in v0.1.3; use account_reserve, the share of a window at which every account is full (95 unless set), and delete the old key", path, row))
				continue
			}
			msg := strings.Join(k, ".") + " is not a key skein knows"
			near := nearest.Key(Config{}, k)
			if near != "" {
				msg += ". Did you mean " + near + "?"
			}
			if keyclass.Refused(k, near) {
				errs = append(errs, fmt.Errorf("%s:%d: %s", path, row, msg))
				continue
			}
			unknown = append(unknown, keyclass.Unknown{Line: row, Msg: msg})
		}
		if len(errs) > 0 {
			return Config{}, errors.Join(errs...)
		}
		c = Config{Unknown: unknown}
		err = toml.NewDecoder(bytes.NewReader(b)).Decode(&c) // the same file, its unknown keys read past
	}
	switch {
	case errors.As(err, &de):
		row, _ := de.Position()
		msg := strings.TrimPrefix(de.Error(), "toml: ")
		if k := de.Key(); len(k) > 0 && strings.HasPrefix(msg, "cannot decode") {
			msg = strings.Join(k, ".") + ": " + msg // go-toml's own names the Go field, not the key
		}
		return Config{}, fmt.Errorf("%s:%d: %s", path, row, msg)
	case err != nil:
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for i, h := range c.Accounts.Homes {
		switch {
		case h.Label == "" || h.Dir == "":
			return Config{}, fmt.Errorf("%s: accounts.homes[%d] needs a label and a dir", path, i)
		case seen[h.Label]:
			return Config{}, fmt.Errorf("%s: accounts.homes label %q is there twice", path, h.Label)
		}
		seen[h.Label] = true
	}
	if err := c.check(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	c.pool()
	if err := c.Launcher.check(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Skein.Path != "" && !filepath.IsAbs(c.Skein.Path) {
		return Config{}, fmt.Errorf("%s: [skein] path %q is not an absolute path", path, c.Skein.Path)
	}
	c.Unknown = append(c.Unknown, c.goingKeys(b)...)
	return c, nil
}

// check is what is wrong with [memory] and [jobs], nil for nothing.
func (c Config) check() error {
	var errs []error
	if m := c.Memory; m != nil {
		errs = append(errs, m.checkRule()...)
		if m.Pressure != "" && !slices.Contains(Pressures, m.Pressure) {
			errs = append(errs, fmt.Errorf("memory.pressure %q is not one of %s", m.Pressure, strings.Join(Pressures, ", ")))
		}
		for k, v := range map[string]string{"swap_used": m.SwapUsed, "available": m.Available, "per_start": m.PerStart, "per_agent": m.PerAgent, "floor_min": m.FloorMin} {
			if _, err := ParseSize(v); v != "" && err != nil {
				errs = append(errs, fmt.Errorf("memory.%s: %w", k, err))
			}
		}
	}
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
	for _, model := range slices.Sorted(maps.Keys(c.Accounts.Scoped)) {
		switch {
		case strings.TrimSpace(model) == "":
			errs = append(errs, errors.New("accounts.scoped: a model's name is empty; the key is the model as the config writes it"))
		case strings.TrimSpace(c.Accounts.Scoped[model]) == "":
			errs = append(errs, fmt.Errorf("accounts.scoped.%q: the window's name is empty; the value is the window as the switcher names it", model))
		}
	}
	if t := c.Guards.AccountReserve; t != nil && (*t <= 0 || *t > 100) {
		errs = append(errs, fmt.Errorf("guards.account_reserve is %g, and a share of a window is above 0 and at most 100", *t))
	}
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

// JobSlots is each queue's slot count, by the name its slots are under: a
// job's own, or its pool's once for all of the pool's jobs, so a
// holder of a pool's slot is counted once.
func (c Config) JobSlots() map[string]int {
	out := make(map[string]int, len(c.Jobs))
	for name, j := range c.Jobs {
		out[j.Queue(name)] = j.Slots
	}
	return out
}

// checkJobs is what is wrong with [jobs] and [pools]: a slot count under
// 1, an except on a job with no commands to leave anything out of, a
// commands or except entry that is no Bash(...) rule, and a
// pool that names no job, a job machine.toml does not have, a job another
// pool holds, a job that sets slots of its own, or is named as another job
// is.
func (c Config) checkJobs() []error {
	var errs []error
	in := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(c.Pools)) {
		p := c.Pools[name]
		if p.Slots < 1 {
			errs = append(errs, fmt.Errorf("pools.%s: slots is %d, and at least 1 has to run", name, p.Slots))
		}
		if len(p.Jobs) == 0 {
			errs = append(errs, fmt.Errorf("pools.%s: jobs names no job to share its slots", name))
		}
		if _, ok := c.Jobs[name]; ok && !slices.Contains(p.Jobs, name) {
			errs = append(errs, fmt.Errorf("pools.%s: jobs.%s has the same name and is not in the pool, so the two would share one queue", name, name))
		}
		for _, j := range p.Jobs {
			job, ok := c.Jobs[j]
			switch {
			case !ok:
				errs = append(errs, fmt.Errorf("pools.%s: machine.toml has no [jobs.%s]", name, j))
			case in[j] != "":
				errs = append(errs, fmt.Errorf("pools.%s: jobs.%s is already in pools.%s", name, j, in[j]))
			case job.Slots != 0:
				errs = append(errs, fmt.Errorf("jobs.%s: slots is set, and pools.%s holds its slots; delete it", j, name))
			}
			in[j] = name
		}
	}
	for name, j := range c.Jobs {
		if j.Slots < 1 && in[name] == "" {
			errs = append(errs, fmt.Errorf("jobs.%s: slots is %d, and at least 1 has to run", name, j.Slots))
		}
		if len(j.Except) > 0 && len(j.Commands) == 0 {
			errs = append(errs, fmt.Errorf("jobs.%s: except leaves out of commands, and the job has none", name))
		}
		if j.Cores < 0 {
			errs = append(errs, fmt.Errorf("jobs.%s: cores is %d, and a run uses 1 core or more (unset leaves it free)", name, j.Cores))
		}
		errs = append(errs, envErrors(name, j.Env)...)
		if j.QuickPackages < 0 {
			errs = append(errs, fmt.Errorf("jobs.%s: quick_packages is %d, and it counts packages (unset or 0 leaves every run in the queue)", name, j.QuickPackages))
		}
		if v := j.StallAfter; v != "" {
			if d, err := time.ParseDuration(v); err != nil || d <= 0 {
				errs = append(errs, fmt.Errorf("jobs.%s.stall_after %q is not a time like 30m", name, v))
			}
		}
		errs = append(errs, checkProves(name, j.Proves)...)
		errs = append(errs, checkSlotRules(name, j)...)
		for key, rules := range map[string][]string{"commands": j.Commands, "except": j.Except} {
			for _, r := range rules {
				if err := bashRule(r); err != nil {
					errs = append(errs, fmt.Errorf("jobs.%s.%s: %w", name, key, err))
				}
			}
		}
		for _, e := range j.Examples {
			if strings.TrimSpace(e) == "" || strings.ContainsAny(e, "\n\r") {
				errs = append(errs, fmt.Errorf("jobs.%s.examples: %q is not one command line", name, e))
			}
		}
	}
	return errs
}

// JobCoreReserve is how many of the machine's cores the jobs' runs leave
// to everything else: the Engine, the hooks and the people at the machine.
const JobCoreReserve = 2

// JobCores is the cores the jobs' slots may all use at once: each queue's
// slots times the most cores a job in it names (a pool's jobs share its
// slots, so the largest run is the one it must hold room for).
func (c Config) JobCores() int {
	per := map[string]int{}
	slots := map[string]int{}
	for name, j := range c.Jobs {
		q := j.Queue(name)
		slots[q] = j.Slots
		per[q] = max(per[q], j.Cores)
	}
	n := 0
	for q, cores := range per {
		n += slots[q] * cores
	}
	return n
}

// CoreErrors is what is wrong with the jobs' cores on a machine of cpus
// cores: slots x cores past the cores less JobCoreReserve, where every
// slot would run at once (the load that made the Engine's hooks miss
// their answer). Jobs with no cores count nothing.
func (c Config) CoreErrors(cpus int) []error {
	limit := cpus - JobCoreReserve
	if n := c.JobCores(); n > limit {
		return []error{fmt.Errorf("[jobs] cores: slots x cores come to %d, past this machine's %d cores less a reserve of %d (%d): lower a job's cores or its slots", n, cpus, JobCoreReserve, limit)}
	}
	return nil
}

// bashRule is what is wrong with r as a [jobs] commands or except entry:
// the runtime's Bash(...) permission-rule form is the only one the match
// reads (jobs.Rule), so anything else matches nothing, and the slot it was
// meant to hold stays free (G-537). It names the rule r likely meant.
func bashRule(r string) error {
	inner, ok := strings.CutPrefix(r, "Bash(")
	if ok && strings.HasSuffix(inner, ")") {
		if strings.TrimSpace(strings.TrimSuffix(inner, ")")) == "" {
			return fmt.Errorf("%q holds no command, so it matches nothing", r)
		}
		return nil
	}
	meant := strings.TrimSpace(r)
	if len(meant) >= len("Bash(") && strings.EqualFold(meant[:len("Bash(")], "Bash(") {
		meant = meant[len("Bash("):]
	}
	meant = "Bash(" + strings.TrimSuffix(meant, ")") + ")"
	return fmt.Errorf("%q is not a Bash(...) rule, so it matches nothing. Did you mean %q?", r, meant)
}

// pool hands each job a pool names the pool's name and slots.
func (c *Config) pool() {
	for name, p := range c.Pools {
		for _, j := range p.Jobs {
			job := c.Jobs[j]
			job.Pool, job.Slots = name, p.Slots
			c.Jobs[j] = job
		}
	}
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

// check is what is wrong with [notify].
func (n Notify) check() []error {
	var errs []error
	if n.Ntfy != "" {
		u, err := url.Parse(n.Ntfy)
		switch {
		case err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Trim(u.Path, "/") == "":
			errs = append(errs, fmt.Errorf("notify.ntfy %q is not a topic URL like https://box.example.com/skein", n.Ntfy))
		case u.Hostname() == "ntfy.sh":
			errs = append(errs, fmt.Errorf("notify.ntfy is on ntfy.sh's public server, where the topic name is the only lock and the messages name the fleet's agents: run one on the tailnet"))
		case u.User != nil:
			errs = append(errs, fmt.Errorf("notify.ntfy holds a login, and skein holds no credential (R6): let the tailnet be the lock"))
		}
	}
	if n.TurnRetries != nil && *n.TurnRetries < 0 {
		errs = append(errs, fmt.Errorf("notify.turn_retries %d is below 0: 0 continues no failed turn", *n.TurnRetries))
	}
	for k, v := range map[string]string{"stall_after": n.StallAfter, "wait_after": n.WaitAfter, "held_after": n.HeldAfter, "turn_retry_gap": n.TurnRetryGap, "quiet_after": n.QuietAfter, "limit_resume_after": n.LimitResumeAfter} {
		if v == "" {
			continue
		}
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("notify.%s %q is not a time like 15m", k, v))
		}
	}
	return errs
}

// HeldDuration is [notify] held_after, 5 minutes when unset.
func (n *Notify) HeldDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.HeldAfter); err == nil && d > 0 {
			return d
		}
	}
	return 5 * time.Minute
}

// RetryGapDuration is [notify] turn_retry_gap, DefaultTurnRetryGap when
// unset.
func (n *Notify) RetryGapDuration() time.Duration {
	if n != nil {
		if d, err := time.ParseDuration(n.TurnRetryGap); err == nil && d > 0 {
			return d
		}
	}
	return DefaultTurnRetryGap
}

// RetryCount is [notify] turn_retries, DefaultTurnRetries when unset.
func (n *Notify) RetryCount() int {
	if n != nil && n.TurnRetries != nil && *n.TurnRetries >= 0 {
		return *n.TurnRetries
	}
	return DefaultTurnRetries
}

// Durations are [notify]'s times, each its default when unset: stall_after
// 15 minutes and wait_after 10.
func (n *Notify) Durations() (stall, wait time.Duration) {
	stall, wait = 15*time.Minute, 10*time.Minute
	if n == nil {
		return stall, wait
	}
	if d, err := time.ParseDuration(n.StallAfter); err == nil && d > 0 {
		stall = d
	}
	if d, err := time.ParseDuration(n.WaitAfter); err == nil && d > 0 {
		wait = d
	}
	return stall, wait
}

// LauncherSSH is the one launcher machine.toml chooses: ssh, to a machine
// of the person's own. It is opt-in, never a default, and skein never
// listens (the operator, 6 Dec, #188).
const LauncherSSH = "ssh"

// Launcher is [launcher]: kind = "ssh" and the host ssh reaches, as the
// person's own ssh config names it. Unset is no ssh launcher. A roster
// never sets it: the roster's launcher key takes the others.
type Launcher struct {
	Kind string `toml:"kind"`
	Host string `toml:"host"`
}

// SSH is the host the ssh launcher reaches, and whether the machine chose
// it.
func (l Launcher) SSH() (string, bool) { return l.Host, l.Kind == LauncherSSH }

// check is what is wrong with [launcher], nil for nothing: a kind other
// than ssh, which is the roster's to choose, an ssh launcher with no host,
// and a host ssh would read as an option or that holds a space.
func (l Launcher) check() error {
	switch {
	case l.Kind == "" && l.Host == "":
		return nil
	case l.Kind != LauncherSSH:
		return fmt.Errorf("launcher.kind %q: machine.toml's [launcher] chooses ssh only; tmux, superset and claude are the roster's launcher key", l.Kind)
	case l.Host == "":
		return errors.New("launcher.host is not set: the ssh launcher needs the host it reaches")
	case strings.HasPrefix(l.Host, "-") || strings.ContainsFunc(l.Host, unicode.IsSpace):
		return fmt.Errorf("launcher.host %q is not a host: it begins with a dash or holds a space", l.Host)
	}
	return nil
}

// Floor is [floor], the policy floor's managed file.
// Write lets setup --apply write it at the runtime's admin location,
// where the person running skein may already write (operator, 6 Dec: "build
// the managed-settings writer OFF by default, turned on per machine by a
// machine.toml key. Without the key, skein reports what it would write and
// where."). False or missing writes nothing. Only the person who owns
// machine.toml sets it; skein never writes it.
type Floor struct {
	Write bool `toml:"write"`
}

// WritesFloor is [floor] write.
func (c Config) WritesFloor() bool { return c.Floor.Write }

// NotifyURL is [notify]'s operator channel address, "" for none.
func (c Config) NotifyURL() string {
	if c.Notify == nil {
		return ""
	}
	return c.Notify.Ntfy
}

// [disk] store_growth: how fast a database of skein's may grow before
// doctor warns of it (#747).

// Watch is the folders [disk] watch lists, none where it is unset.
func (c Config) Watch() []string {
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
func (c Config) StoreGrowth() int64 {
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
