package cmd

// doctor, what this machine gives skein and what it is missing, read-only:
// the claude it would run and whether its version is one skein has read,
// every config home and the built-in settings skein relies on in each, the
// account switcher, machine.toml, R4's account guard, the git locks a
// stopped git left in the roster's repositories, the layout of each
// agent's workspace and what it costs, and the workspaces a launcher made
// for agents the roster no longer declares. It changes nothing,
// and never a setting of Claude's (R10: they are the person's), nor a lock.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/doctor/hostfacts"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// DoctorReport is doctor --json, schema 1.
type DoctorReport struct {
	Schema int `json:"schema"`
	Claude struct {
		Version string `json:"version,omitempty"`
		Tested  bool   `json:"tested"`
		Unread  string `json:"unread,omitempty"`
		// Notes are what Claude is not known to do whole (spec.Noter).
		Notes []string `json:"notes,omitempty"`
	} `json:"claude"`
	Homes []DoctorHome `json:"homes"`
	// Contract is, per agent of the roster doctor ran in, the latest week's
	// hook that met a brief of another contract version.
	Contract []DoctorContract `json:"contract"`
	Cswap    DoctorCswap      `json:"cswap"`
	Machine  string           `json:"machine"` // read, none, or why it did not read
	Locks    DoctorLocks      `json:"locks"`
	// Access is what the roster needs of the machine's logins: how many
	// repos were read, and a finding for each that is missing.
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
	Unarmed  []string `json:"unarmed,omitempty"` // hooksIn's red, exit 1
	Jobs     []string `json:"jobs"`              // what each job's rules catch, as check says it
	// ActsAs is, for each remote launcher the roster uses, the caller skein
	// is to it, so that is never hidden.
	ActsAs []string `json:"actsAs"`
	// Plugin is which skein the machine's plugin and each candidate's own
	// plugin run.
	Plugin DoctorPlugin `json:"plugin"`
	// Layouts are the roster's agents by the layout their launcher gives
	// their workspaces, with what each layout costs its host.
	Layouts []DoctorLayout `json:"layouts"`
	// Orphans are what a launcher made for an agent the roster no longer
	// declares: setup archives each that is not kept.
	Orphans []DoctorOrphan `json:"orphans"`
	// Unseen are the records of workspaces a launcher's last listing did
	// not hold: kept until the agent's next stop or start finds the
	// workspace gone, or, for an agent not in the roster, a person's to clear.
	Unseen []DoctorUnseen `json:"unseen"`
	// Runs is what the ledger gained in the last hour, read always.
	Runs lifecycle.Runs `json:"runs"`
	// Floor is the roster's policy floor for a person to install, nil
	// with no roster.
	Floor *DoctorFloor `json:"floor,omitempty"`
	Disk  []string     `json:"disk"` // free, scratch, the [disk] watch folders
	// Launcher is the launcher the roster's agents run on here and the file
	// that named it, nil with no roster.
	Launcher *roster.LauncherChoice `json:"launcher,omitempty"`
	// SSH is the ssh launcher's host and what doctor found of it, only where
	// machine.toml chose it.
	SSH []doctor.SSHHost `json:"ssh,omitempty"`
	// Forge is what the machine's fleets called of the forge in the last hour.
	Forge *DoctorForge `json:"forge,omitempty"`
	// Dirs are the folders skein made, each with the roster that owns it,
	// an orphan marked.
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
	Present  bool     `json:"present"`
	Accounts []string `json:"accounts,omitempty"` // labels
	// Windows is each account's limit windows, named as the plan names them.
	Windows   []string `json:"windows,omitempty"`
	Active    string   `json:"active,omitempty"`
	Threshold *float64 `json:"threshold,omitempty"`
	Unread    []string `json:"unread,omitempty"`
}

// DoctorOptions are doctor's flags. File is the roster whose agents are
// placed in their homes, left out when there is none.
type DoctorOptions struct {
	JSON bool
	File string
}

// Doctor reads and prints the report: 0 when everything read, failed when
// something could not be, and not ready when an access is missing, as up
// ends for the start it blocks.
func Doctor(o DoctorOptions) int {
	r := ReadDoctor(context.Background(), time.Now, o.File)
	code := min(len(r.Unread)+len(r.Unarmed), ending.Code(ending.Failed)) // or a clone whose pushes run none of its hooks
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
	// the run's folders, read once here at doctor's start
	dirs, unread := FoldersOrUnread()
	if unread != "" {
		r.Unread = append(r.Unread, unread)
	}
	r.Access.Findings, r.Layouts, r.Orphans, r.Unseen = []DoctorFinding{}, []DoctorLayout{}, []DoctorOrphan{}, []DoctorUnseen{}
	deadProjects(dirs, &r)
	r.Plugin = readPlugins(ctx, dirs)
	r.Warnings = append(append(r.Warnings, hostFaults(ctx)...), pluginWarnings(dirs, r.Plugin)...)
	if r.Plugin.Unread != "" {
		r.Unread = append(r.Unread, "skein's plugin: "+r.Plugin.Unread)
	}
	r.Locks = readLocks(ctx, now(), lockDirs(dirs, file))
	r.Warnings = slices.Concat(r.Warnings, lockWarnings(r.Locks), fetchFailures(dirs, file), bareWarnings(ctx, dirs, file))
	switch line, unread := rosterBehind(ctx, dirs, rosterAt(dirs, file), file, false); {
	case unread != "":
		r.Unread = append(r.Unread, rosterUnread(unread))
	case line != "":
		r.Warnings = append(r.Warnings, line)
	}
	if line := forgelimit.Line(dirs.State, now()); line != "" {
		r.Warnings = append(r.Warnings, line)
	}
	if line, err := observe.RefusedWrites(dirs.State, now()); err != nil {
		r.Unread = append(r.Unread, "the writes refused: "+err.Error())
	} else if line != "" {
		r.Warnings = append(r.Warnings, line)
	}
	r.Forge = readForgeHour(dirs, now())
	r.Unread = append(r.Unread, prefixed("the git locks: ", r.Locks.Unread)...)
	rt := spec.Wired.Runtime("").Maker.Make(nil, nil, nil)
	if n, ok := rt.(spec.Noter); ok {
		r.Claude.Notes = n.Notes()
	}
	info, err := rt.Detect(ctx)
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
	found, homes, _, err := machineHomesIn(ctx, dirs)
	if err != nil {
		r.Unread = append(r.Unread, "the config homes: "+err.Error())
		return r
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
			d.Unread = account.Pathless(h.Err)
			r.Unread = append(r.Unread, h.Label+": "+d.Unread)
			r.Homes = append(r.Homes, d)
			continue
		}
		report, noContinue, err := spec.Wired.Runtime("").Doctor.HomeSettings(h.Dir)
		if err != nil {
			d.Unread = "settings.json: " + account.Pathless(err)
			r.Unread = append(r.Unread, h.Label+": "+d.Unread)
		}
		d.Settings = report
		if noContinue {
			r.Warnings = append(r.Warnings, h.Label+": autoContinueAtUsageLimit is off, so a session stopped by a usage limit waits for a person")
		}
		r.Warnings = append(r.Warnings, licenceNotes(h, def)...)
		r.Homes = append(r.Homes, d)
	}
	r.Unarmed, r.Warnings = hooksIn(ctx, dirs, file, append(r.Warnings, placeRoster(ctx, dirs, file, found, r.Homes)...))
	remote, acts := reachRoster(ctx, dirs, file)
	r.Warnings, r.ActsAs = append(r.Warnings, remote...), append(r.ActsAs, acts...)
	readWorktrees(ctx, dirs, file, &r)
	r.Access.Repos, r.Access.Findings = rosterAccess(ctx, dirs, file, lh, r.Homes)
	r.Contract, r.Unread = readContract(dirs, file, now(), r.Unread)
	project, limit := loadedRoster(dirs, file).RunsWarn()
	r.Runs = lifecycle.RunsGrowth(dirs, project, limit, now())
	readDisk(dirs, file, project, &r)
	r.Warnings = append(r.Warnings, programWarnings(ctx, dirs)...)
	r.Floor, r.Launcher = rosterFloor(dirs, file), rosterLauncher(dirs, file)
	ofSessions := statusRead{dirs: dirs}.sessionWarnings
	r.Warnings = append(r.Warnings, slices.Concat(sessionsHeldTwice(ctx, homes), r.Runs.Warnings(), ofSessions(ctx, file), inboundHeld(ctx, dirs, file), guardFindings(dirs, file), watchWarnings(ctx, dirs, file), looseEngine(ctx, dirs), stoppedEngine(ctx, dirs), lateAnswers(dirs, project, now()), compactWarnings(ctx, dirs))...)
	switch {
	case errors.Is(found.ReportErr, account.ErrNoSwitcher):
	case found.ReportErr != nil:
		r.Cswap.Unread = append(r.Cswap.Unread, account.Pathless(found.ReportErr))
	default:
		r.Cswap.Present, r.Cswap.Windows = true, found.Report.Windows()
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
		r.Machine = account.Pathless(cfgErr)
		r.Unread = append(r.Unread, "machine.toml: "+r.Machine)
	}
	for _, u := range cfg.Unknown { // read past, as fleet check says of them
		r.Warnings = append(r.Warnings, fmt.Sprintf("machine.toml:%d: %s", u.Line, u.Msg))
	}
	hostfacts.SSHInto(ctx, cfg.Launcher.SSH, SSHProbe, SSHNeeds, &r.SSH, &r.Unread)
	on := cfg.Guards.AccountGuard()
	r.Guard.Account = map[bool]string{true: "on", false: "off"}[on]
	dir, _ := switcherIn(ctx) //nolint:errcheck // no home folder leaves the switcher unread, which the guard's verdict says
	g := &guard.Account{Accounts: accountsAt(dir, func() []account.Home { return found.Homes }), On: on, Reserve: cfg.Guards.AccountReserve, Now: now}
	acct, pickErr := found.Account(account.Auto)
	v := g.Check(ctx, guard.Start{Account: account.Auto, Acct: acct, PickErr: pickErr})
	r.Guard.Verdict = v.Reason
	if v.Refused {
		r.Guard.Verdict = "a start now would be refused: " + v.Reason
	}
	return r
}

// printDoctor is the report a line a topic: names past three are counted, and
// lines that say the same of several are one. --json has each. The policy
// floor's file is last, for a person to copy.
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
	for _, n := range r.Claude.Notes {
		con.Log("%s %s", con.Column("", 14), con.Note(n))
	}
	for _, h := range r.Homes {
		con.Log("%s %s", con.Column(h.Label, 14), homeWords(h))
	}
	switch c := r.Cswap; {
	case c.Present:
		con.Log("%s %s", con.Column("cswap", 14), strings.Join(append([]string{fmt.Sprintf("%d accounts, %s active", len(c.Accounts), c.Active)}, c.Windows...), " · "))
	case len(c.Unread) > 0:
		con.Log("%s %s", con.Column("cswap", 14), con.Bad("not read"))
	default:
		con.Log("%s %s", con.Column("cswap", 14), con.Note("none on this machine"))
	}
	con.Log("%s %s", con.Column("machine.toml", 14), con.Note(r.Machine))
	con.Log("%s %s %s", con.Column("skein", 14), r.Plugin.Installed, con.Note("installed (from "+r.Plugin.From+")"))
	con.Log("%s %s", con.Column("http hook", 14), con.Note(r.Plugin.HTTPHook))
	if r.Forge != nil {
		con.Log("%s %s", con.Column("forge", 14), con.Note(forgeHourLine(*r.Forge)))
	}
	printLocks(r.Locks)
	printEach(con.Note, "jobs  ", ui.Fold(r.Jobs))
	printAccess(r)
	printHostLists(r)
	con.Log("%s %s: %s", con.Column("account guard", 14), r.Guard.Account, con.Note(r.Guard.Verdict))
	printContract(r.Contract)
	for _, a := range r.ActsAs {
		con.Log("%s %s", con.Column("acts as", 14), a)
	}
	printEach(con.Attn, "warning: ", ui.Fold(r.Warnings))
	printEach(con.Bad, "not read: ", ui.Fold(r.Unread))
	printEach(con.Bad, "hooks: ", ui.Fold(r.Unarmed))
	printFloorFile(r.Floor)
}

// homeWords is what h's line says of a config home: where it was found, its
// account, the settings skein relies on, those at Claude's default counted,
// and the agents that start in it.
func homeWords(h DoctorHome) string {
	line := h.Source
	if h.Account != "" {
		line += ", account " + h.Account
	}
	parts, defaults := []string{con.Note(line)}, 0
	if h.Unread != "" {
		parts = append(parts, con.Bad("not read: "+h.Unread))
	}
	for _, s := range h.Settings {
		if s.Default {
			defaults++
			continue
		}
		parts = append(parts, s.Key+" "+s.Value)
	}
	if defaults > 0 {
		parts = append(parts, con.Note(plural(defaults, "setting", "settings")+" at Claude's default"))
	}
	if len(h.Agents) > 0 {
		parts = append(parts, "starts here: "+someAgents(h.Agents))
	}
	return strings.Join(parts, " · ")
}

// someAgents is names, or how many they are past three.
func someAgents(names []string) string {
	if len(names) > 3 {
		return plural(len(names), "agent", "agents")
	}
	return strings.Join(names, ", ")
}

// printContract is a line for each pair of versions agents were briefed at
// and hooked with, naming the agents and the latest time.
func printContract(found []DoctorContract) {
	type pair struct{ brief, binary, fix string }
	var order []pair
	of, last := map[pair][]string{}, map[pair]time.Time{}
	for _, c := range found {
		k := pair{c.Brief, c.Binary, c.Fix}
		if _, ok := of[k]; !ok {
			order = append(order, k)
		}
		of[k] = append(of[k], c.Agent)
		if c.At.After(last[k]) {
			last[k] = c.At
		}
	}
	for _, k := range order {
		was, its := "was", "its"
		if len(of[k]) > 1 {
			was, its = "were", "their"
		}
		con.Info("%s", con.Attn(fmt.Sprintf("contract: %s %s briefed at version %s and %s hook is version %s (%s): %s",
			someAgents(of[k]), was, k.brief, its, k.binary, last[k].Format("2006-01-02 15:04Z"), k.fix)))
	}
}

// deadProjects adds a warning for each registered project whose roster can no
// longer be run, with the line that drops it.
func deadProjects(d paths.Dirs, r *DoctorReport) {
	ps, err := projectscope.Projects(d)
	if err != nil {
		r.Unread = append(r.Unread, "the list of fleets: "+err.Error())
		return
	}
	for _, p := range ps {
		if p.Status == projectscope.Missing || p.Status == projectscope.Unreadable || p.Status == projectscope.Renamed {
			r.Warnings = append(r.Warnings, fmt.Sprintf("fleet %s is %s: %v; skein fleet remove %s drops it", p.Name, p.Status, p.Err, p.Name))
		}
	}
}
