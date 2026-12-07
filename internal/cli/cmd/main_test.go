package cmd

import (
	"context"
	"errors"
	"flag"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/adapters/notify"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/adapters/service"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// roomyDisk is a disk of the tests' own, far above the disk guard's floor.
var roomyDisk = func() spec.DiskReading { n := int64(500 << 30); return spec.DiskReading{Path: "/state", Free: &n} }()

// TestMain confines every test here: claude is the fake, there is no
// account switcher and no machine.toml, so no test reads the machine's.
func TestMain(m *testing.M) {
	SetConsole(NewConsole())          // the tests' session, set once before any test (console.go)
	hook.ReadEvent = claude.ReadEvent // the binary wires it (cmd/skein/wire_claude.go)
	hook.Encode, hook.EncodeDeny = claude.Encode, claude.EncodeDeny
	spec.RegisterTranscripts(transcript.Reader{}) // and these (wire_transcript.go, wire_claude.go)
	spec.RegisterSessionFiles(claude.SessionFiles{})
	spec.RegisterProcesses(proc.Reader{})                                         // and the process table (wire_proc.go)
	WatchLog = daylog.Streams                                                     // and the watch's day log (wire_daylog.go)
	AccountsAt = func(dir string, homes func() []spec.ConfigHome) spec.Accounts { // and the guard's port (wire_cswap.go)
		return &accounts.Port{Src: accounts.Cswap{Dir: dir}, Homes: homes}
	}
	spec.RegisterVerdicts(runlog.Reader) // and the E2E verdicts' parser (wire_runlog.go)
	spool.Register()                     // and the spool the round reads its agents' ends from (wire_spool.go)
	spec.RegisterEvents(wiredEvents)     // with the Engine's rows beside them, as there
	ledger.Register()                    // and the ledger the Orchestrator's code appends through (wire_ledger.go)
	registry.Wire()                      // and the registry of projects owners reads (wire_registry.go)
	// the disk guard reads a disk of the test's own, never the machine's,
	// so a box low on space plans as any other (#3475)
	machineInfo = func(state string) machine.Info { i := machine.Read(state); i.Disk = roomyDisk; return i }
	// no reading of a login reaches the network: a test that wants
	// one missing sets its own
	readAccess = reached
	// the repository's root is read as the binary reads it (#771)
	GitRead = gitread.DefaultBranch{}
	// skein's folders, read from the test's environment as the binary reads its own (#3455)
	ReadDirs = testDirs
	ReadLogin = signedInTo
	// the Service, as cmd/skein's wire hands it in (#781)
	Service = service.New()
	// whether a program is there, as wire_service.go hands it in
	Runnable = machine.Runnable
	// the Engine's list, as wire_worker.go hands it in
	Engine = spec.Engine{List: worker.At}
	// the operator channel registry, as cmd/skein's wire() fills it
	notify.Register(&spec.Channel)
	// a short git read past three seconds at a load of 19 is the machine (#211)
	gitread.SetTimeout(2 * time.Minute)
	// the agent or lander this runs under is not the one under test
	code, err := testkit.Main(tests(func() int {
		// the tests run in child processes side by side, each with its own env and globals (#3450)
		flag.Parse() // Shard reads the run's flags, and m.Run parses them once
		if code, parent := clitest.Shard(context.Background(), false); parent {
			return code
		}
		tmp, err := os.MkdirTemp("", "skein-cmd-test")
		if err != nil {
			panic(err)
		}
		claudeStandIn, err := clitest.FakeClaude()
		if err != nil {
			panic(err)
		}
		// doctor measures the build caches it names; here none exists, so it
		// walks nothing, where the machine's holds millions of entries (#3159).
		// A doctor test that wants a real cache sets its own variable to a
		// folder it made, with t.Setenv.
		for k, v := range map[string]string{
			"SKEIN_CLAUDE": claudeStandIn, "SKEIN_CSWAP_DIR": tmp + "/no-switcher", "XDG_CONFIG_HOME": tmp,
			"GOCACHE": tmp + "/no-gocache", "GOMODCACHE": tmp + "/no-modcache",
			"GOLANGCI_LINT_CACHE": tmp + "/no-lint-cache", "PLAYWRIGHT_BROWSERS_PATH": tmp + "/no-browsers",
		} {
			if err := os.Setenv(k, v); err != nil {
				panic(err)
			}
		}
		// the index is the test's own, never the machine's
		openIndex = func(paths.Dirs) (*index.Index, error) {
			return index.Open(context.Background(), tmp+"/index", index.Options{Format: transcript.CheckpointVersion})
		}
		// the launchers and the runtime, as cmd/skein's wire registers them (#787, #782 to #784, #844)
		if err := errors.Join(tmux.Register(spec.Wired), superset.Register(spec.Wired), claude.Register(spec.Wired, "")); err != nil {
			panic(err)
		}
		code := m.Run()
		_ = os.RemoveAll(tmp)
		return code
	}), testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.Keep(clitest.ShardVars()...), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// The commands run here in process, and the agent this suite runs
// in, if it does, is not the one under test: none of its variables is set.
//
// What it costs when this fails: a test reads the variables of the agent running the suite, and passes or fails with who ran it.
func TestNoAgentsVariableReachesTheCommands(t *testing.T) {
	for _, k := range []string{"SKEIN_AGENT", "SKEIN_PROJECT", "SKEIN_KIND", "SKEIN_CONFIG", "SKEIN_START_ID"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Errorf("%s=%s reaches the commands", k, v)
		}
	}
}

// tests is the package's own setup and then its tests, run inside Main's
// isolation as m.Run is: what it sets in the environment is the tests'.
type tests func() int

// Run runs them.
func (f tests) Run() int { return f() }

// wiredEvents is the build's event source, as cmd/skein wires it, reading
// the rows of the test's EngineReads, and where a test sets none, an Engine
// that holds a row for every line of the state folder's spool.
func wiredEvents(state string) spec.EventSource {
	return statusread.Events{State: state, Reads: func(state string) spec.EngineReads {
		if EngineReads != nil {
			return EngineReads(state)
		}
		return spoolRows{paths.Dirs{State: state}}
	}}
}

// spoolRows is that Engine.
type spoolRows struct{ d paths.Dirs }

func (r spoolRows) EventsOfKind(_ context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	rd, err := spool.Between(r.d, project, from, to)
	return slices.DeleteFunc(rd.Events, func(e spec.SpoolEvent) bool { return kind != "" && e.Kind != kind }), err
}

func (spoolRows) AgentStates(context.Context, string) ([]spec.AgentState, error) { return nil, nil }
