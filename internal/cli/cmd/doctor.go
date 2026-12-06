package cmd

// doctor, what this machine gives skein and what it is missing, read-only:
// the claude it would run and whether its version is one skein has read,
// every config home and the built-in settings skein relies on in each, the
// account switcher, machine.toml, R4's account guard, the git locks a
// stopped git left in the roster's repositories, the layout of each
// agent's workspace and what it costs, and the workspaces a launcher made
// for agents the roster no longer declares (G-619). It changes nothing,
// and never a setting of Claude's (R10: they are the person's), nor a lock.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/doctor/hostfacts"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
)

// DoctorReport is doctor --json, schema 1.
type DoctorReport struct {
	Schema int `json:"schema"`
	Claude struct {
		Version string `json:"version,omitempty"`
		Tested  bool   `json:"tested"`
		Unread  string `json:"unread,omitempty"`
	} `json:"claude"`
	Homes []DoctorHome `json:"homes"`
	// Contract is, per agent of the roster doctor ran in, the latest week's
	// hook that met a brief of another contract version (G-513).
	Contract []DoctorContract `json:"contract"`
	Cswap    DoctorCswap      `json:"cswap"`
	Machine  string           `json:"machine"` // read, none, or why it did not read
	Index    DoctorIndex      `json:"index"`
	Locks    DoctorLocks      `json:"locks"`
	// Access is what the roster needs of the machine's logins: how many
	// repos were read, and a finding for each that is missing (G-603).
	Access struct {
		Repos    int             `json:"repos"`
		Findings []DoctorFinding `json:"findings"`
	} `json:"access"`
	Guard struct {
		Account string `json:"account"` // on or off
		Verdict string `json:"verdict"` // the guard's answer for an auto start now
	} `json:"guard"`
	// Warnings are what works and should not be relied on; Unread is what
	// could not be read, which makes doctor end failed.
	Warnings []string `json:"warnings"`
	Unread   []string `json:"unread"`
	Unarmed  []string `json:"unarmed,omitempty"` // #3482: armedIn's red, exit 1
	Jobs     []string `json:"jobs"`              // #909: what each job's rules catch, as check says it
	// ActsAs is, for each remote launcher the roster uses, the caller skein
	// is to it, so that is never hidden (#222).
	ActsAs []string `json:"actsAs"`
	// Plugin is which skein the machine's plugin and each candidate's own
	// plugin run (B-652).
	Plugin DoctorPlugin `json:"plugin"`
	// Layouts are the roster's agents by the layout their launcher gives
	// their workspaces, with what each layout costs its host (G-619).
	Layouts []DoctorLayout `json:"layouts"`
	// Orphans are what a launcher made for an agent the roster no longer
	// declares (G-619): setup --apply archives each that is not kept.
	Orphans []DoctorOrphan `json:"orphans"`
	// Unseen are the records of workspaces a launcher's last listing did
	// not hold (B-662): kept until the agent's next stop or start finds the
	// workspace gone, or, for an agent not in the roster, a person's to clear.
	Unseen []DoctorUnseen `json:"unseen"`
	// Runs is what runs.jsonl gained in the last hour, read always (#417).
	Runs lifecycle.Runs `json:"runs"`
	// Floor is the roster's policy floor for a person to install, nil
	// with no roster (#1859).
	Floor *DoctorFloor `json:"floor,omitempty"`
	Disk  []string     `json:"disk"` // free, scratch, the shared caches (#3481)
	// SSH is the ssh launcher's host and what doctor found of it, only where
	// machine.toml chose the launcher (#4424).
	SSH []doctor.SSHHost `json:"ssh,omitempty"`
	// Dirs are the folders skein made, each with the roster that owns it,
	// an orphan marked (#2504).
	Dirs []doctor.Folder `json:"dirs"`
}

// DoctorUnseen is one of them, since when, whether the roster still
// declares its agent, and its record's file.
type DoctorUnseen struct {
	Launcher  string    `json:"launcher"`
	Agent     string    `json:"agent"`
	Workspace string    `json:"workspace"`
	Since     time.Time `json:"since"`
	Declared  bool      `json:"declared"`
	Record    string    `json:"record"`
}

// DoctorLayout is one layout the roster's agents have.
type DoctorLayout struct {
	Launcher string   `json:"launcher"`
	Layout   string   `json:"layout"`
	Agents   []string `json:"agents"`
	Cost     string   `json:"cost"`
}

// DoctorOrphan is one of them: whose it was, and why it is kept, if it is.
type DoctorOrphan struct {
	Launcher  string `json:"launcher"`
	Agent     string `json:"agent,omitempty"`
	Workspace string `json:"workspace"`
	Kept      string `json:"kept,omitempty"`
}

// DoctorContract is one agent's latest contract.mismatch: which brief version
// met which binary, when, and what to do.
type DoctorContract struct {
	Agent  string    `json:"agent"`
	Brief  string    `json:"brief"`
	Binary string    `json:"binary"`
	At     time.Time `json:"at"`
	Fix    string    `json:"fix"`
}

// contractWindow is how far back doctor reads the spool for mismatches.
const contractWindow = 7 * 24 * time.Hour

// DoctorHome is one config home, by its label.
type DoctorHome struct {
	Label   string `json:"label"`
	Source  string `json:"source"`
	Account string `json:"account,omitempty"`
	Unread  string `json:"unread,omitempty"`
	// Agents are the roster agents of the project in the folder doctor
	// ran in that would start in this home now.
	Agents   []string       `json:"agents,omitempty"`
	Settings []spec.Setting `json:"settings,omitempty"`
}

// DoctorCswap is the account switcher as read.
type DoctorCswap struct {
	Present   bool     `json:"present"`
	Accounts  []string `json:"accounts,omitempty"` // labels
	Active    string   `json:"active,omitempty"`
	Threshold *float64 `json:"threshold,omitempty"`
	Unread    []string `json:"unread,omitempty"`
}

// DoctorOptions are doctor's flags. File is the roster whose agents are
// placed in their homes, left out when there is none.
type DoctorOptions struct {
	JSON bool
	File string
	// RebuildIndex empties the index and reads every transcript into it
	// again, with --apply (R1).
	RebuildIndex bool
}

// Doctor reads and prints the report: 0 when everything read, failed when
// something could not be, and not ready when an access is missing, as up
// ends for the start it blocks (G-603).
func Doctor(o DoctorOptions) int {
	if o.RebuildIndex {
		return RebuildIndex()
	}
	r := ReadDoctor(context.Background(), time.Now, o.File)
	code := min(len(r.Unread)+len(r.Unarmed), ending.Code(ending.Failed)) // or a clone whose pushes run none of its hooks (#3482)
	if slices.ContainsFunc(r.Access.Findings, func(f DoctorFinding) bool { return len(f.Blocks) > 0 || f.Unread }) {
		code = doctor.Blocked()
	}
	if o.JSON {
		if c := printJSON(r); c != 0 {
			return c
		}
		return code
	}
	printDoctor(r)
	return code
}

// ReadDoctor is the report, with the agents of the roster at file in the
// homes they start in when there is one.
func ReadDoctor(ctx context.Context, now func() time.Time, file string) DoctorReport {
	var r DoctorReport
	r.Schema, r.Homes, r.Warnings, r.Unread, r.Contract, r.ActsAs, r.Disk, r.Dirs = 1, []DoctorHome{}, []string{}, []string{}, []DoctorContract{}, []string{}, []string{}, []doctor.Folder{}
	// the run's folders, read once here at doctor's start (#3455)
	dirs, unread := FoldersOrUnread()
	if unread != "" {
		r.Unread = append(r.Unread, unread)
	}
	r.Access.Findings, r.Layouts, r.Orphans, r.Unseen = []DoctorFinding{}, []DoctorLayout{}, []DoctorOrphan{}, []DoctorUnseen{}
	deadProjects(dirs, &r)
	r.Plugin = readPlugins(dirs)
	r.Warnings = append(append(r.Warnings, hostFaults(ctx)...), pluginWarnings(dirs, r.Plugin)...)
	if r.Plugin.Unread != "" {
		r.Unread = append(r.Unread, "skein's plugin: "+r.Plugin.Unread)
	}
	r.Locks = readLocks(ctx, now(), lockDirs(dirs, file))
	r.Warnings = slices.Concat(r.Warnings, lockWarnings(r.Locks), fetchFailures(dirs, file))
	switch line, unread := rosterBehind(ctx, file, false); {
	case unread != "":
		r.Unread = append(r.Unread, rosterUnread(unread))
	case line != "":
		r.Warnings = append(r.Warnings, line)
	}
	r.Unread = append(r.Unread, prefixed("the git locks: ", r.Locks.Unread)...)
	info, err := spec.Wired.Runtime("").Maker.Make(nil, nil, nil).Detect(ctx)
	if err != nil {
		r.Claude.Unread = err.Error()
		r.Unread = append(r.Unread, "claude: "+err.Error())
	} else {
		tested := spec.Wired.Runtime("").Doctor.TestedVersions()
		r.Claude.Version, r.Claude.Tested = info.Version, slices.Contains(tested, info.Version)
		if !r.Claude.Tested {
			r.Warnings = append(r.Warnings, fmt.Sprintf("claude %s is a version skein has not read the session list of (tested: %v); it is read tolerantly, and a key it lost reads as unknown", info.Version, tested))
		}
	}
	found, homes, _, err := machineHomes(dirs)
	if err != nil {
		r.Unread = append(r.Unread, "the config homes: "+err.Error())
		return r
	}
	r.Index = readIndex(ctx, dirs, homes)
	if r.Index.Unread != "" {
		r.Unread = append(r.Unread, "the index: "+r.Index.Unread)
	}
	def, lh := defaultFeatures(found.Homes), []logins.Home(nil)
	for _, h := range found.Homes {
		d := DoctorHome{Label: h.Label, Source: h.Source}
		lh = append(lh, logins.Home{Label: h.Label, Dir: h.Dir, Default: h.Default})
		if found.ReportErr == nil {
			if a, ok := found.Report.AccountOf(h); ok {
				d.Account = a.Label()
			}
		}
		if h.Err != nil {
			d.Unread = accounts.Pathless(h.Err)
			r.Unread = append(r.Unread, h.Label+": "+d.Unread)
			r.Homes = append(r.Homes, d)
			continue
		}
		report, noContinue, err := spec.Wired.Runtime("").Doctor.HomeSettings(h.Dir)
		if err != nil {
			d.Unread = "settings.json: " + accounts.Pathless(err)
			r.Unread = append(r.Unread, h.Label+": "+d.Unread)
		}
		d.Settings = report
		if noContinue {
			r.Warnings = append(r.Warnings, h.Label+": autoContinueAtUsageLimit is off, so a session stopped by a usage limit waits for a person")
		}
		r.Warnings = append(r.Warnings, licenceNotes(h, def)...)
		r.Homes = append(r.Homes, d)
	}
	r.Warnings, r.Unarmed = append(r.Warnings, placeRoster(ctx, dirs, file, found, r.Homes)...), armedIn(ctx, dirs, file)
	remote, acts := reachRoster(ctx, dirs, file)
	r.Warnings, r.ActsAs = append(r.Warnings, remote...), append(r.ActsAs, acts...)
	readWorktrees(ctx, dirs, file, &r)
	r.Access.Repos, r.Access.Findings = rosterAccess(ctx, dirs, file, lh, r.Homes)
	r.Contract, r.Unread = readContract(dirs, file, now(), r.Unread)
	project, limit := loadedRoster(dirs, file).RunsWarn()
	r.Runs = lifecycle.RunsGrowth(dirs, project, limit, now())
	readDisk(dirs, file, project, &r)
	r.Floor = rosterFloor(dirs, file)
	guardsOff := statusRead{dirs: dirs}.guardsOff
	r.Warnings = append(r.Warnings, slices.Concat(sessionsHeldTwice(ctx, homes), r.Runs.Warnings(), guardsOff(ctx, file), inboundHeld(ctx, dirs, file), guardFindings(dirs, file), watchWarnings(ctx, dirs, file), staleWatchWarnings(dirs, file))...)
	switch {
	case errors.Is(found.ReportErr, accounts.ErrNoSwitcher):
	case found.ReportErr != nil:
		r.Cswap.Unread = append(r.Cswap.Unread, accounts.Pathless(found.ReportErr))
	default:
		r.Cswap.Present = true
		for _, a := range found.Report.Accounts {
			r.Cswap.Accounts = append(r.Cswap.Accounts, a.Label())
			if a.Active {
				r.Cswap.Active = a.Label()
			}
		}
		r.Cswap.Threshold = found.Report.SwitchPct
		r.Cswap.Unread = append(r.Cswap.Unread, found.Report.Unread...)
	}
	r.Unread = append(r.Unread, prefixed("cswap: ", r.Cswap.Unread)...)
	r.Machine = "read"
	cfg, cfgErr := thisMachineConfig(dirs)
	if cfgErr != nil {
		r.Machine = accounts.Pathless(cfgErr)
		r.Unread = append(r.Unread, "machine.toml: "+r.Machine)
	}
	hostfacts.SSHInto(ctx, cfg.Launcher.SSH, SSHProbe, SSHNeeds, &r.SSH, &r.Unread)
	on := cfg.Guards.AccountGuard()
	r.Guard.Account = map[bool]string{true: "on", false: "off"}[on]
	dir, _ := accounts.Dir()
	g := &guard.Account{Accounts: accountsAt(dir, func() []accounts.Home { return found.Homes }), On: on, Reserve: cfg.Guards.AccountReserve, Now: now}
	acct, pickErr := found.Account(accounts.Auto)
	v := g.Check(ctx, guard.Start{Account: accounts.Auto, Acct: acct, PickErr: pickErr})
	r.Guard.Verdict = v.Reason
	if v.Refused {
		r.Guard.Verdict = "a start now would be refused: " + v.Reason
	}
	return r
}

func printDoctor(r DoctorReport) {
	if r.Claude.Unread != "" {
		con.Log("%s %s", con.Column("claude", 14), con.Bad(r.Claude.Unread))
	} else {
		tested := con.Good("tested")
		if !r.Claude.Tested {
			tested = con.Attn("untested")
		}
		con.Log("%s %s, %s", con.Column("claude", 14), r.Claude.Version, tested)
	}
	for _, h := range r.Homes {
		line := h.Source
		if h.Account != "" {
			line += ", account " + h.Account
		}
		con.Log("%s %s", con.Column(h.Label, 14), con.Note(line))
		if h.Unread != "" {
			con.Info("  %s", con.Bad("not read: "+h.Unread))
		}
		if len(h.Agents) > 0 {
			con.Info("  %s %s", con.Column("starts here", 36), strings.Join(h.Agents, ", "))
		}
		for _, s := range h.Settings {
			v := s.Value
			if s.Default {
				v += con.Note(" (Claude's default)")
			}
			con.Info("  %s %s", con.Column(s.Key, 36), v)
		}
	}
	switch {
	case r.Cswap.Present:
		con.Log("%s %d accounts, %s active", con.Column("cswap", 14), len(r.Cswap.Accounts), r.Cswap.Active)
	case len(r.Cswap.Unread) > 0:
		con.Log("%s %s", con.Column("cswap", 14), con.Bad("not read"))
	default:
		con.Log("%s %s", con.Column("cswap", 14), con.Note("none on this machine"))
	}
	con.Log("%s %s", con.Column("machine.toml", 14), con.Note(r.Machine))
	con.Log("%s %s %s", con.Column("skein", 14), r.Plugin.Installed, con.Note("installed (from "+r.Plugin.From+")"))
	printIndex(r.Index)
	printLocks(r.Locks)
	printEach(con.Note, "jobs  ", r.Jobs)
	printAccess(r)
	printHostLists(r)
	con.Log("%s %s: %s", con.Column("account guard", 14), r.Guard.Account, con.Note(r.Guard.Verdict))
	for _, c := range r.Contract {
		con.Info("%s", con.Attn(fmt.Sprintf("contract: %s was briefed at version %s and its hook is version %s (%s): %s",
			c.Agent, c.Brief, c.Binary, c.At.Format("2006-01-02 15:04Z"), c.Fix)))
	}
	for _, a := range r.ActsAs {
		con.Log("%s %s", con.Column("acts as", 14), a)
	}
	printEach(con.Attn, "warning: ", r.Warnings)
	printEach(con.Bad, "not read: ", r.Unread)
	printEach(con.Bad, "hooks: ", r.Unarmed)
}

// deadProjects adds a warning for each registered project whose roster can no
// longer be run, with the line that drops it (#185).
func deadProjects(d paths.Dirs, r *DoctorReport) {
	ps, err := registry.Projects(d)
	if err != nil {
		r.Unread = append(r.Unread, "the project registry: "+err.Error())
		return
	}
	for _, p := range ps {
		if p.Status == registry.Missing || p.Status == registry.Unreadable || p.Status == registry.Renamed {
			r.Warnings = append(r.Warnings, fmt.Sprintf("project %s is %s: %v; skein projects forget %s --apply drops it", p.Name, p.Status, p.Err, p.Name))
		}
	}
}
