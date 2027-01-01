package contract

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// errAway is a forge, a git or a host that did not answer.
var errAway = errors.New("not reached")

// named is a Notifier with a name and nothing to send.
type named struct{}

func (named) Name() string { return "named" }

func (named) Send(context.Context, spec.Route, spec.Note, []spec.Button) (spec.Delivery, error) {
	return spec.Delivery{}, nil
}

func (named) Routes() []spec.Route { return []spec.Route{{Kind: "topic", Addr: "acme"}} }

// The channel registry a build wires: no address is no Notifier, and a
// warning; one is a Notifier.
//
// What it costs when this fails: a machine with no channel gets a Notifier
// whose every notice fails, and the operator hears nothing of it.
func TestAChannelRegistryKeepsThePort(t *testing.T) {
	Notifier(t, func(*testing.T) NotifierCase {
		return NotifierCase{Addr: "https://box.example.com/skein", Channels: spec.Channels{
			For: func(addr string) spec.Notifier {
				if addr == "" {
					return nil
				}
				return named{}
			},
			Missing: func(addr string) string {
				if addr == "" {
					return "no channel"
				}
				return ""
			},
		}}
	})
}

// table is a process table held in memory: Alive answers from it as the
// adapter does from ps, a pid not in it is gone.
type table spec.ProcTable

func (t table) ReadTable() (spec.ProcTable, error) { return spec.ProcTable(t), nil }

func (t table) Alive(pid int, start string) spec.Tri {
	p, ok := t[pid]
	if !ok || start != "" && p.Start != start {
		return spec.No
	}
	return spec.Yes
}

func (t table) Tree(root int) ([]spec.Proc, error) { return spec.ProcTable(t).Tree(root), nil }

// A table in memory: a dead pid is not alive.
//
// What it costs when this fails: a pid a crashed agent left reads as its
// session still running, and nothing restarts it.
func TestAProcessTableKeepsThePort(t *testing.T) {
	const start = "Sun Nov  1 09:00:00 2026"
	Processes(t, func(*testing.T) ProcessesCase {
		return ProcessesCase{Live: 41, LiveStart: start, Dead: 4242, Processes: table{
			1:  {PID: 1, Name: "first", Start: "Sat Oct 31 08:00:00 2026"},
			41: {PID: 41, PPID: 1, Name: "claude", Start: start},
			42: {PID: 42, PPID: 41, Name: "node", Start: start},
		}}
	})
}

// unreadGit is a Git whose every read fails, as git does in a folder that is
// no repository.
type unreadGit struct{}

func (unreadGit) FetchIfOld(context.Context, string, time.Duration, time.Time) (time.Time, error) {
	return time.Time{}, errAway
}
func (unreadGit) Files(context.Context, string, string) ([]string, error) { return nil, errAway }
func (unreadGit) Show(context.Context, string, string) ([]byte, error)    { return nil, errAway }
func (unreadGit) Blobs(context.Context, string, string) (map[string]string, error) {
	return nil, errAway
}
func (unreadGit) Blame(context.Context, string, string) ([]spec.Blamed, error) { return nil, errAway }
func (unreadGit) Status(context.Context, string) (spec.Worktree, error) {
	return spec.Worktree{Why: "not a git repository"}, errAway
}
func (unreadGit) NoRemote(context.Context, string) ([]string, error) { return nil, errAway }
func (unreadGit) Root(context.Context, string) (string, error)       { return "", errAway }
func (unreadGit) LastCommit(context.Context, string, []string) (spec.LastCommit, error) {
	return spec.LastCommit{}, errAway
}

// A Git that reads nothing: an unreadable worktree is unread.
//
// What it costs when this fails: a worktree git could not read stops as
// clean, and its unsaved work is lost (R3).
func TestAnUnreadableGitKeepsThePort(t *testing.T) {
	Git(t, func(*testing.T) GitCase { return GitCase{Git: unreadGit{}, Unreadable: "/agents/builder-2"} })
}

// awayForge is a Forge that cannot reach its forge.
type awayForge struct{}

func (awayForge) State(context.Context, string) (string, error)         { return "", errAway }
func (awayForge) DefaultBranch(context.Context, string) (string, error) { return "", errAway }
func (awayForge) RunLog(context.Context, string, string, string) (spec.RunLogFile, error) {
	return spec.RunLogFile{}, errAway
}
func (awayForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) { return "", errAway }
func (awayForge) Protection(context.Context, string, string) (spec.Protection, error) {
	return spec.Protection{Unread: "not reached"}, errAway
}
func (awayForge) Reviews(context.Context, string) ([]spec.Review, error) { return nil, errAway }
func (awayForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	return nil, spec.ErrNotBuilt
}
func (awayForge) Pulls(context.Context, string) ([]spec.Pull, error) { return nil, errAway }
func (awayForge) Runs(context.Context, string, time.Time) ([]spec.CIRun, error) {
	return nil, errAway
}
func (awayForge) Run(context.Context, string, string) (spec.CIRun, error) {
	return spec.CIRun{}, errAway
}

// A Forge that cannot reach its forge: every answer is an error.
//
// What it costs when this fails: a forge that is down reads as a pull
// request with no reviews and a branch that requires none.
func TestAnUnreachableForgeKeepsThePort(t *testing.T) {
	Forge(t, func(*testing.T) ForgeCase {
		return ForgeCase{Forge: awayForge{}, Repo: "acme/app", Branch: "main", Ticket: "acme/app#1", PR: "acme/app#2"}
	})
}

// host is a Service whose host holds the units in units, by path, and the
// jobs it took in jobs, by label.
type host struct {
	units map[string]string // path to the program it runs
	jobs  map[string]spec.ServiceJob
}

func (h host) State(_ context.Context, label string) (spec.ServiceJob, error) {
	return h.jobs[label], nil
}

func (host) Install(context.Context, spec.ServiceUnit) error { return nil }

func (host) Enable(context.Context, spec.ServiceUnit) error { return nil }

func (h host) Disable(_ context.Context, label string) error { return h.run(label) }

func (h host) Remove(_ context.Context, label string) error { return h.run(label) }

func (h host) Restart(_ context.Context, label string) error { return h.run(label) }

func (h host) Start(_ context.Context, label string) error { return h.run(label) }

func (h host) Move(context.Context, spec.ServiceUnit) (bool, error) { return false, nil }

// run is nil for a label the host took.
func (h host) run(label string) error {
	if _, ok := h.jobs[label]; !ok {
		return errAway
	}
	return nil
}

func (host) Label(project string) string    { return "com.example.skein." + project }
func (host) Manager() spec.ServiceManager   { return spec.ManagerLaunchd }
func (host) Ways() spec.ServiceWays         { return spec.ServiceWays{} }
func (host) EngineLabel() string            { return "com.example.skein.engine" }
func (host) Unit(u spec.ServiceUnit) []byte { return []byte(u.Label) }
func (host) Units() ([]string, error)       { return nil, nil }

func (host) UnitFile(label string) (string, error) {
	return "/box/units/" + label, nil
}
func (host) UnitHolds(string, []byte) bool                { return false }
func (host) UnitPath(skein, _ string, _ ...string) string { return skein }

func (h host) UnitProgram(path string) (string, error) {
	p, ok := h.units[path]
	if !ok {
		return "", errAway
	}
	return p, nil
}

// A host in memory: a missing unit names no program.
//
// What it costs when this fails: skein says the watch is installed when the
// host loaded nothing, and the fleet does not come back after a reboot.
func TestAServiceHostKeepsThePort(t *testing.T) {
	Service(t, func(*testing.T) ServiceCase {
		return ServiceCase{Label: "com.example.skein.acme", Missing: "/box/units/com.example.skein.gone", Service: host{
			units: map[string]string{"/box/units/com.example.skein.hub": "/box/bin/skein"},
			jobs:  map[string]spec.ServiceJob{"com.example.skein.hub": {Installed: true, Path: "/box/units/com.example.skein.hub", PID: 77, Phase: spec.PhaseRunning}},
		}}
	})
}
