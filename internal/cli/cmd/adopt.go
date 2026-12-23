package cmd

// adopt, an ad-hoc session into the roster with its conversation kept: a
// line under [agents], and the agent's binding to the session, so its next
// start resumes it. The session is found in
// `claude agents --json` in every config home, or, exited, in their session
// records (G-119). --dry-run writes nothing (R1, R2): the roster names it only
// when a person says so.

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// AdoptOptions are adopt's arguments and flags.
type AdoptOptions struct {
	File string
	// Session is the session's id, its background short id, or its name.
	Session string
	// As is the agent it becomes.
	As string
	// Kind is its kind: "" for builder, or for an agent the roster
	// declares, the kind its line has.
	Kind      string
	Repo      string
	Team      string
	ReportsTo string
	// Dir adopts a session whose folder is outside the project's home
	// where it is, as the agent's dir.
	Dir bool
	// Closed adopts a session that has ended, found by its transcript in
	// the config homes, not in Claude's list.
	Closed bool
	// Now is the binding's time. Zero is the clock's.
	Now time.Time
	// dirs is skein's folders, which Adopt read at its start.
	dirs paths.Dirs
}

// SourceAdopt is the binding's source for a session adopt bound, where
// SessionStart writes startup, resume, clear, compact or fork.
const SourceAdopt = bound.SourceAdopt

// homeLabel is what an account may be: a home's label as the roster holds
// it (formation's accountOK).
var homeLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// homeAgents is the folder under a project's home that holds its agents'
// worktrees.
const homeAgents = "agents"

// An adoption is what adopt writes for one session.
type adoption struct {
	rd        spec.SessionRead
	account   string
	agentFile string
	kindFile  string
	next      []byte
	old       *bound.Binding
	// declared is an agent the roster has already, whose line adopt keeps;
	// kind is the agent's kind, from its line or from --kind.
	declared bool
	kind     string
	// changed is whether the roster's text changes: a declared agent's
	// line changes only to take a dir.
	changed bool
	// transcript is the closed session's file, and its size.
	transcript string
	size       int64
}

// BigTranscript is the size above which resuming a transcript is warned of:
// Claude reads the whole file into memory on a resume.
const BigTranscript = 50 << 20

// Adopt makes the session o.Session the roster agent o.As.
func Adopt(o AdoptOptions) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	ui.Fleet.Store(t.Formation.Project)
	o.dirs = d
	ad, code := planAdopt(t, o)
	if code != 0 {
		return code
	}
	rd := ad.rd
	switch {
	case !ad.declared:
		con.Change("add %s to %s  %s", o.As, t.Formation.Name(), edit.EntryText(ad.next, o.As))
	case ad.changed:
		con.Change("set %s's dir in %s  %s", o.As, t.Formation.Name(), edit.EntryText(ad.next, o.As))
	default:
		con.Info("%s is in %s already, and its line stays as it is  %s", o.As, t.Formation.Name(), edit.EntryText(ad.next, o.As))
	}
	planKindFile(ad.kindFile, ad.kind)
	if ad.account != "" {
		con.Change("write %s/%s.toml  account = %q, the config home the session runs in, where its conversation is", formation.AgentsDir, o.As, ad.account)
	}
	verb := "bind"
	if ad.old != nil {
		verb = "rebind"
	}
	if o.Closed {
		closedPlan(o, ad, t.Formation.Name())
		if con.DryRun() {
			return dryRan("nothing written")
		}
		if code := writeAdoption(d, t, o, ad); code != 0 {
			return code
		}
		return ui.End(ui.Done(fmt.Sprintf("imported closed session %s as %s, %s %s", short(rd.Record.SessionID), o.As, article(ad.kind), ad.kind)))
	}
	con.Change("%s %s to session %s  in the %s home, so its next start resumes the conversation", verb, o.As, rd.Record.SessionID, orDefault(rd.Home))
	if ad.old != nil {
		con.Info("%s's old binding named session %s, which it no longer does", o.As, short(ad.old.SessionID))
	}
	start := names.Expand(names.Tool + " {start} " + o.As + "")
	if lifecycle.IsExited(rd) {
		con.Info("the session has exited, and its record names its conversation and its folder, %s, where %s resumes it", ui.Name(rd.Record.Cwd), start)
	} else {
		con.Info("the session %s where it runs: skein starts and closes nothing of it (R2, R3). End it there, and %s resumes it", sessionNow(rd), start)
	}
	if con.DryRun() {
		return dryRan("nothing written")
	}
	if code := writeAdoption(d, t, o, ad); code != 0 {
		return code
	}
	return ui.End(ui.Done(fmt.Sprintf("imported session %s as %s, %s %s", short(rd.Record.SessionID), o.As, article(ad.kind), ad.kind)))
}

// planAdopt is what adopting o's session writes, or the code it refuses with.
func planAdopt(t *domainroster.Tree, o AdoptOptions) (adoption, int) {
	f := t.Formation
	var ad adoption
	declared, isDeclared := f.Agent(o.As)
	ad.declared = isDeclared
	if code := adoptAs(t, &o, &ad); code != 0 {
		return ad, code
	}
	reads, unread, err := listSessions(context.Background(), o.dirs) //nolint:forbidigo // the command has no context of its own, as on main (the line only takes the run's Dirs)
	if err != nil {
		return ad, ending.As(ending.Failed, ui.Die("could not find Claude's config homes: %v", err))
	}
	var rd spec.SessionRead
	var code int
	if o.Closed {
		rd, code = findClosed(o.dirs, &ad, reads, unread, o.Session)
	} else {
		rd, code = findAdoptable(o.dirs, reads, unread, o.Session)
	}
	if code != 0 {
		return ad, code
	}
	ad.rd = rd
	cands, _ := candidates(rootCtx(), o.dirs, f)
	if agent := lifecycle.Owner(rd, o.As, reads, cands); agent != "" {
		return ad, ending.As(ending.Usage, ui.Die("session %s is %s's already", short(rd.Record.SessionID), agent))
	}
	if code := adoptBound(f, o, reads, &ad); code != 0 {
		return ad, code
	}
	dir, why := adoptFolder(f, o, declared, rd.Record.Cwd)
	if why != "" {
		return ad, ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	repo, to := newLineOwner(f, o)
	if repo == "" {
		return ad, ending.As(ending.Usage, ui.Die("%s has no agent to take a repo from: give --repo owner/name", ui.Name(o.File)))
	}
	if code := adoptAccount(t, o.As, &ad); code != 0 {
		return ad, code
	}
	src, err := os.ReadFile(o.File)
	if err != nil {
		return ad, ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	ad.next = src
	if !isDeclared {
		ad.next = insertEntry(src, entryLine(AddOptions{Name: o.As, Kind: o.Kind, Team: o.Team}, to, repo))
	}
	if dir != "" {
		if ad.next, err = edit.SetEntry(ad.next, o.As, map[string]string{"dir": o.dirs.Tilde(dir)}); err != nil {
			return ad, ui.Die("%s", err)
		}
	}
	if after, code := loadNext(o.dirs, o.File, ad.next); after == nil {
		return ad, code
	}
	ad.changed = string(ad.next) != string(src)
	if !isDeclared {
		ad.kindFile = kindFileFor(t, o.Kind)
	}
	return ad, 0
}

// adoptBound keeps in ad the binding the agent has to another session, or
// refuses where that session still runs.
func adoptBound(f *formation.Formation, o AdoptOptions, reads []spec.SessionRead, ad *adoption) int {
	old, err := bound.Read(rootCtx(), o.dirs, f.Project, o.As)
	if err != nil || old.SessionID == ad.rd.Record.SessionID {
		return 0
	}
	if live, ok := lifecycle.BoundLive(old, o.As, reads); ok {
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s is bound to session %s, which still runs in %s: import binds an agent no live session has",
			o.As, short(live.Record.SessionID), ui.Name(live.Record.Cwd)))))
	}
	ad.old = &old
	return 0
}

// adoptFolder is the dir the agent's new line takes, "" for none, and why
// the session's folder cwd can't be the agent's. declared is the agent's
// line in the roster, the zero Agent where it has none.
func adoptFolder(f *formation.Formation, o AdoptOptions, declared formation.Agent, cwd string) (string, string) {
	if o.Closed {
		return "", "" // the resume is by path, so the agent's folder is its own
	}
	if declared.Dir != "" {
		return "", declaredDir(o.dirs, f, declared, cwd)
	}
	return adoptDir(f, o, cwd)
}

// newLineOwner is the repo and the reports_to of the agent's new line: o's own,
// else the first agent's repo, "" where there is none, and the team's lead.
func newLineOwner(f *formation.Formation, o AdoptOptions) (repo, to string) {
	repo, to = o.Repo, o.ReportsTo
	if repo == "" && len(f.Agents) > 0 {
		repo = f.Agents[0].Repo
	}
	if to == "" && o.Team != "" {
		to = f.Teams[o.Team].Lead
	}
	return repo, to
}

// adoptAs checks the agent o adopts as, and sets ad's kind: a new agent's
// is --kind's, builder when unset, and a declared agent's is its line's.
func adoptAs(t *domainroster.Tree, o *AdoptOptions, ad *adoption) int {
	a, ok := t.Formation.Agent(o.As)
	if !ok {
		if o.Kind == "" {
			o.Kind = "builder"
		}
		ad.kind = o.Kind
		if why := addRefusal(t, AddOptions{Name: o.As, Kind: o.Kind, Team: o.Team, ReportsTo: o.ReportsTo}); why != "" {
			return ending.As(ending.Usage, ui.Die("%s", why))
		}
		return 0
	}
	// A roster may name the agent before its session is adopted, so that
	// others report to it from the start: the line is the
	// roster's, and a flag that says otherwise is refused.
	e, err := t.Resolve(o.As)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%s's config: %v", o.As, err))
	}
	ad.kind = e.Kind
	has := []string{e.Kind, a.Repo, a.Team, a.ReportsTo} // adoptFlags' order
	for i, kv := range adoptFlags(*o) {
		if kv[1] != "" && kv[1] != has[i] {
			line := kv[0] + " " + has[i]
			if has[i] == "" {
				line = "no " + kv[0]
			}
			return ending.As(ending.Usage, ui.Die("%s is in %s already with %s, not %s: import binds it as its line has it, so drop %s or change the line",
				o.As, t.Formation.Name(), line, kv[1], kv[0]))
		}
	}
	return 0
}

// adoptAccount sets the account ad writes for agent: the label of the
// config home its session runs in, unless that is the default home, or
// the agent's config has that account already.
func adoptAccount(t *domainroster.Tree, agent string, ad *adoption) int {
	home := ad.rd.Home
	if home == "" || home == spec.DefaultLabel {
		return 0
	}
	if e, err := t.Resolve(agent); ad.declared && err == nil && e.Account == home {
		return 0
	}
	if !homeLabel.MatchString(home) {
		return ending.As(ending.Usage, ui.Die("the session runs in the config home %q, a label the roster cannot hold as an account: give that home a label of a-z, 0-9, - and _ in machine.toml", home))
	}
	ad.account = home
	ad.agentFile = filepath.Join(t.Dir(), formation.AgentsDir, agent+".toml")
	if _, err := os.Stat(ad.agentFile); err == nil {
		return ending.As(ending.Usage, ui.Die("%s/%s.toml is there already, and import writes the session's account into a new one", formation.AgentsDir, agent))
	}
	return 0
}

// declaredDir is why a session working in cwd can't be the declared agent
// a, whose line names its dir: a resume runs there, and Claude finds a
// conversation by its folder. "" when it can.
func declaredDir(d paths.Dirs, f *formation.Formation, a formation.Agent, cwd string) string {
	want, err := f.AgentDir(d, a)
	if same, serr := lifecycle.SameFolder(want, cwd); err != nil || (same && serr == nil) { // a folder that can't be told is refused
		return ""
	}
	return fmt.Sprintf("%s's dir is %s and the session works in %s, so its next start would not find the conversation: change %s's dir, or import a session that works there",
		a.Name, ui.Name(want), ui.Name(cwd), a.Name)
}

// writeAdoption writes what planAdopt planned: the kind's file, the
// account's, the roster, then the binding.
func writeAdoption(d paths.Dirs, t *domainroster.Tree, o AdoptOptions, ad adoption) int {
	if code := writeKindFile(ad.kindFile, ad.kind); code != 0 {
		return code
	}
	if ad.account != "" {
		if err := os.MkdirAll(filepath.Dir(ad.agentFile), 0o750); err != nil {
			return ui.Die("could not make %s: %v", formation.AgentsDir, err)
		}
		if err := edit.Create(ad.agentFile, fmt.Appendf(nil, "# %s's own: the config home its imported session ran in.\naccount = %q\n", o.As, ad.account)); err != nil {
			return ui.Die("could not write %s: %v", ui.Name(ad.agentFile), err)
		}
	}
	if ad.changed {
		if err := edit.Save(o.File, ad.next); err != nil {
			return ui.Die("could not write %s: %v", ui.Name(o.File), err)
		}
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	r := ad.rd.Record
	b := bound.Binding{Project: t.Formation.Project, Agent: o.As, SessionID: r.SessionID, Cwd: r.Cwd,
		PIDStart: r.ProcStart, Source: SourceAdopt, At: now.UTC()}
	if o.Closed {
		b.Source, b.Transcript = bound.SourceAdoptClosed, ad.transcript
	}
	if r.PID > 0 && !o.Closed {
		pid := r.PID
		b.PID = &pid
	}
	if err := bound.Write(rootCtx(), d, b); err != nil {
		return ui.Die("wrote %s, and could not write %s's binding, so its next start is fresh: %v", t.Formation.Name(), o.As, err)
	}
	// The ledger's line is what reads the agent as a session to resume, not
	// one never started.
	if err := ledger.Append(d, ledger.Line{At: now, Project: t.Formation.Project, Agent: o.As, Action: ledger.Adopted, Reason: "imported session " + r.SessionID, By: caller()}); err != nil {
		return ui.Die("bound %s to its session, and could not log it in the ledger, so its next start is fresh: %v", o.As, err)
	}
	return 0
}

// findClosed is the closed session id's transcript in the config homes: a
// session Claude's list names, in any home, is live elsewhere and refused,
// and so is an id the homes cannot be read for, or that two transcripts
// hold. ad takes the transcript and its size.
func findClosed(d paths.Dirs, ad *adoption, reads []spec.SessionRead, unread []string, id string) (spec.SessionRead, int) {
	if !spec.Wired.Runtime("").Homes.IsSessionID(id) {
		return spec.SessionRead{}, ending.As(ending.Usage, ui.Die("--closed takes a session's full id, as in a transcript's file name: %q is not one", id))
	}
	for _, rd := range reads {
		if rd.Record.SessionID == id {
			return spec.SessionRead{}, ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("session %s is in claude agents --json (%s home, %s): it is not closed. Import it without --closed, or end it first",
				short(id), orDefault(rd.Home), ui.Name(rd.Record.Cwd)))))
		}
	}
	if len(unread) > 0 {
		return spec.SessionRead{}, ending.As(ending.Failed, ui.Die("could not read every config home, so session %s may be live in one (R5): %s", short(id), strings.Join(unread, "; ")))
	}
	_, homes, hunread, err := machineHomes(d)
	if err != nil {
		return spec.SessionRead{}, ending.As(ending.Failed, ui.Die("could not find Claude's config homes: %v", err))
	}
	found, funread := spec.Wired.Runtime("").Homes.Find(homes, id)
	if len(found) == 0 && len(hunread)+len(funread) > 0 {
		return spec.SessionRead{}, ending.As(ending.Failed, ui.Die("no transcript for session %s in the homes read, and these could not be read: %s", short(id), strings.Join(append(hunread, funread...), "; ")))
	}
	switch len(found) {
	case 0:
		return spec.SessionRead{}, ending.As(ending.Usage, ui.Die("no transcript %s.jsonl under projects/ in any config home", id))
	case 1:
	default:
		var at []string
		for _, f := range found {
			at = append(at, f.Path)
		}
		return spec.SessionRead{}, ending.As(ending.Usage, ui.Die("session %s has %d transcripts, and Claude refuses an id held twice: %s. Remove the copy that is not it", short(id), len(found), strings.Join(at, "; ")))
	}
	ad.transcript, ad.size = found[0].Path, found[0].Size
	return spec.SessionRead{Home: found[0].Home.Label, Record: spec.Session{SessionID: id}}, 0
}

// closedPlan says what adopting a closed session writes into roster.
func closedPlan(o AdoptOptions, ad adoption, roster string) {
	rd := ad.rd
	switch {
	case !ad.declared:
		con.Change("add %s to %s  %s", o.As, roster, edit.EntryText(ad.next, o.As))
	default:
		con.Info("%s is in %s already, and its line stays as it is  %s", o.As, roster, edit.EntryText(ad.next, o.As))
	}
	planKindFile(ad.kindFile, ad.kind)
	if ad.account != "" {
		con.Change("write %s/%s.toml  account = %q, the config home the session ran in, where its conversation is", formation.AgentsDir, o.As, ad.account)
	}
	verb := "bind"
	if ad.old != nil {
		verb = "rebind"
	}
	con.Change("%s %s to the closed session %s  its next start runs claude --resume %s", verb, o.As, rd.Record.SessionID, ad.transcript)
	con.Info("the transcript is %s", sizeOf(ad.size))
	if ad.size > BigTranscript {
		ui.Warn("the transcript is over %s: Claude reads all of it into memory on a resume, so the start may be slow or run short of memory", sizeOf(BigTranscript))
	}
}

// findAdoptable is the exited session the homes' records hold, where the
// list names none and every home read (G-119), else findSession's.
func findAdoptable(d paths.Dirs, reads []spec.SessionRead, unread []string, key string) (spec.SessionRead, int) {
	_, homes, _, err := machineHomes(d)
	if err != nil {
		return findSession(reads, unread, key)
	}
	rd, end, err := lifecycle.AdoptExited(context.Background(), homes, reads, unread, key) //nolint:forbidigo // as listSessions' call in planAdopt
	switch {
	case err != nil:
		return rd, ending.As(end, ui.Die("%v", err))
	case rd.Record.SessionID != "":
		return rd, 0
	}
	return findSession(reads, unread, key)
}

// findSession is the one session key names in reads: its id, its
// background short id, or its name. None, or more than one, is refused.
func findSession(reads []spec.SessionRead, unread []string, key string) (spec.SessionRead, int) {
	var got []spec.SessionRead
	for _, rd := range reads {
		r := rd.Record
		if rd.Err == nil && key != "" && (r.SessionID == key || r.ShortID == key || r.Name == key) {
			got = append(got, rd)
		}
	}
	switch {
	case len(got) == 1 && got[0].Record.SessionID == "":
		return spec.SessionRead{}, ending.As(ending.Failed, ui.Die("%s names no session id in claude agents --json, so there is no conversation to resume", key))
	case len(got) == 1 && got[0].Record.Cwd == "":
		return spec.SessionRead{}, ending.As(ending.Failed, ui.Die("session %s names no folder in claude agents --json", key))
	case len(got) == 1:
		return got[0], 0
	case len(got) > 1:
		var ids []string
		for _, rd := range got {
			ids = append(ids, fmt.Sprintf("%s in %s (%s home)", rd.Record.SessionID, ui.Name(rd.Record.Cwd), orDefault(rd.Home)))
		}
		return spec.SessionRead{}, ending.As(ending.Usage, ui.Die("%s is %d sessions: %s. Give its session id", key, len(got), strings.Join(ids, "; ")))
	case len(unread) > 0:
		return spec.SessionRead{}, ending.As(ending.Failed, ui.Die("no session %s in the config homes read, and these could not be read, so it may be in one (R5): %s", key, strings.Join(unread, "; ")))
	}
	return spec.SessionRead{}, ending.As(ending.Usage, ui.Die("no session has the id or the name %s in claude agents --json, in any config home", key))
}

// adoptDir is the dir the agent's line takes, "" when the session works in
// <home>/agents/<as> already, or why the folder can't be the agent's.
func adoptDir(f *formation.Formation, o AdoptOptions, cwd string) (string, string) {
	for _, repo := range slices.Sorted(maps.Keys(f.Clones)) {
		if c, err := f.CloneDir(o.dirs, repo); err == nil && lifecycle.MaybeSame(c, cwd) { // one that can't be told is refused
			return "", fmt.Sprintf("the session works in %s, your clone of %s, which no agent works in: start it in a worktree of its own", ui.Name(cwd), repo)
		}
	}
	home, err := f.HomeDir(o.dirs)
	if err != nil {
		return "", "could not tell where the fleet's home is: " + err.Error()
	}
	rel, inside, err := lifecycle.Inside(home, cwd)
	if err != nil {
		return "", fmt.Sprintf("where %s is against the fleet's home %s can't be told: %v", ui.Name(cwd), ui.Name(home), err)
	}
	if !inside {
		if o.Dir {
			return filepath.Clean(cwd), ""
		}
		return "", fmt.Sprintf("the session works in %s, outside the fleet's home %s. %s imports the folder where it is",
			ui.Name(cwd), ui.Name(home), adoptLine(o)+" --dir")
	}
	parts := strings.Split(rel, string(filepath.Separator))
	switch {
	case parts[0] == "repos":
		return "", fmt.Sprintf("the session works in %s, a main clone, which no agent works in: start it in a worktree of its own", ui.Name(cwd))
	case parts[0] == homeAgents && len(parts) == 2 && parts[1] == o.As:
		return "", ""
	case parts[0] == homeAgents && len(parts) > 2 && parts[1] == o.As:
		return filepath.Clean(cwd), ""
	case parts[0] == homeAgents && len(parts) >= 2:
		return "", fmt.Sprintf("the session works in %s, the folder of an agent called %s, so it is imported --as %s or not at all", ui.Name(cwd), parts[1], parts[1])
	}
	return filepath.Clean(cwd), ""
}

// adoptLine is the command line that adopts as o says.
func adoptLine(o AdoptOptions) string {
	s := names.Expand(names.Tool + " {adopt} " + o.Session + " --as " + o.As)
	for _, kv := range adoptFlags(o) {
		if kv[1] != "" && (kv[0] != "--kind" || kv[1] != "builder") {
			s += " " + kv[0] + " " + kv[1]
		}
	}
	if o.Dir {
		s += " --dir"
	}
	if o.Closed {
		s += " --closed"
	}
	return s
}

// adoptFlags are o's flags that name the agent's line, each with its value.
func adoptFlags(o AdoptOptions) [][2]string {
	return [][2]string{{"--kind", o.Kind}, {"--repo", o.Repo}, {"--team", o.Team}, {"--reports-to", o.ReportsTo}}
}

// sessionNow says what the list says the session is doing.
func sessionNow(rd spec.SessionRead) string {
	switch rd.Record.Status {
	case spec.StatusBusy:
		return "is working"
	case spec.StatusIdle:
		return "is idle"
	case spec.StatusWaiting:
		return "is waiting on a person"
	case "":
		return "stays"
	}
	return "is " + rd.Record.Status
}

func orDefault(home string) string {
	if home == "" {
		return spec.DefaultLabel
	}
	return home
}
