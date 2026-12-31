package cmd

import (
	"context"
	"errors"
	"flag"
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/adapters/notify"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/adapters/service"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/eventbook"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
	"github.com/birdtable/skein/internal/view/read"
)

// roomyDisk is a disk of the tests' own, far above the disk guard's floor.
var roomyDisk = func() spec.DiskReading { n := int64(500 << 30); return spec.DiskReading{Path: "/state", Free: &n} }()

// madeMachine is the machine the tests run on: a Linux box, not WSL, with
// room to start on. This one's kernel is not read, so no verdict depends on
// where the tests run, and doctor under WSL wants a wsl.conf reader the
// package does not wire.
func madeMachine(string) machine.Info {
	used, swap, free, load := int64(16<<30), int64(0), int64(48<<30), 1.0
	boot := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	return machine.Info{RAM: 64 << 30, Cores: 8, Used: &used, Swap: &swap, Available: &free,
		Pressure: roster.PressureNormal, Load: &load, Boot: &boot, Disk: roomyDisk, WSL: spec.No}
}

// roomyMachine is this machine for skein job and the rounds' prune, on
// roomyDisk: the free disk of the machine the tests run on decides neither.
type roomyMachine struct{ spec.JobMachine }

func (roomyMachine) Disk(string) spec.DiskReading { return roomyDisk }

// bindings are the agents' bindings the tests' program keeps, a fleet's
// table each state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var bindings bindingfake.ByState

// configs are the configs the tests' program keeps, a fleet's tables each
// state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var configs configfake.ByState

// TestMain confines every test here: claude is the fake, there is no
// account switcher and no machine.toml, so no test reads the machine's.
func TestMain(m *testing.M) {
	spec.RegisterProjectRows(projectfake.At) // the registry of projects is rows of the Engine's database, one fake a state folder
	SetConsole(NewConsole())                 // the tests' session, set once before any test (console.go)
	hook.ReadEvent = claude.ReadEvent        // the binary wires it (cmd/internal/wire/wire_claude.go)
	spec.RegisterSameFolder(dirs.SameFolder) // a folder in another letter case is asked of this machine (wire_dirs.go)
	machine.Wire()                           // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	jobs, err := spec.WiredJobMachine()
	if err != nil {
		panic(err) // machine.Wire wired it
	}
	spec.RegisterJobMachine(roomyMachine{jobs})
	SetConsole(NewConsole())          // the tests' session, set once before any test (console.go)
	hook.ReadEvent = claude.ReadEvent // the binary wires it (cmd/internal/wire/wire_claude.go)
	hook.Encode, hook.EncodeDeny = claude.Encode, claude.EncodeDeny
	spec.RegisterTranscripts(transcript.Reader{}) // and these (wire_transcript.go, wire_claude.go)
	spec.RegisterSessionFiles(claude.SessionFiles{})
	spec.RegisterProcesses(&noClaudeRunning{})                                    // and the process table (wire_proc.go), with no claude in its command lines
	AccountsAt = func(dir string, homes func() []spec.ConfigHome) spec.Accounts { // and the guard's port (wire_cswap.go)
		return &account.Port{Src: account.Cswap{Dir: dir}, Homes: homes}
	}
	spec.RegisterVerdicts(runlog.Reader)       // and the E2E verdicts' parser (wire_runlog.go)
	event.Register()                           // and the record of an event an Orchestrator step sends (wire_event.go)
	spec.RegisterEvents(wiredEvents)           // with the Engine's rows beside them, as there
	ledger.Register()                          // and the ledger the Orchestrator's code appends through (wire_ledger.go)
	inbox.Use(inbox.NewMemory())               // and the notes, held in this process where the binary holds them in the Engine's table (wire_inbox.go)
	account.Wire()                             // and the switcher and the bindings the view reads
	bound.Wire()                               // (wire_cswap.go, wire_dirs.go)
	registry.Wire()                            // and the registry of projects owners reads (wire_registry.go)
	projectscope.Wire()                        // and its projects opened, which the view serves
	observe.WirePhase(gitread.DefaultBranch{}) // and the phase the view's reader asks for (wire_gitread.go)
	read.Wired = read.Host{Machine: madeMachine, Procs: proc.ReadTable, Alive: proc.Alive, Footprint: proc.Footprint, ProcStart: proc.When,
		Git: gitread.Read, Branches: gitread.DefaultBranch{}} // and the view's reads of this machine (wire_machine.go, wire_proc.go, wire_gitread.go)
	// the guards and doctor read the made machine too
	MachineInfo = madeMachine
	// no reading of a login reaches the network: a test that wants
	// one missing sets its own
	readAccess = reached
	// the repository's root is read as the binary reads it
	GitRead = gitread.DefaultBranch{}
	// skein's folders, read from the test's environment as the binary reads its own
	ReadDirs, ReadDirsIn = testDirs, dirs.ReadHere
	ReadLogin = signedInTo
	// the Service, as cmd/skein's wire hands it in
	UseService(service.New())
	// whether a program is there, as wire_service.go hands it in
	Runnable = machine.Runnable
	// the Engine's list, as wire_worker.go hands it in
	Engine = spec.Engine{List: memoryList}
	// what a start launched and a run made, as wire_engineclient.go hands in the door's
	EngineLaunches = memoryLaunches
	spec.RegisterHolds(memoryHolds)
	statusread.Rounds = worker.LastRound // and the last round's reader (wire_worker.go)
	// the operator channel registry, as cmd/skein's wire() fills it
	notify.Register(&spec.Channel)
	// a short git read past three seconds at a load of 19 is the machine
	gitread.SetTimeout(2 * time.Minute)
	// the agent or lander this runs under is not the one under test
	bound.Use(bindings.Rows) // the bindings held in this process, as the binary reaches the Engine's table (wire_dirs.go)
	configrecord.Use(configs.Rows)
	code, err := testkit.Main(tests(func() int {
		// the tests run in child processes side by side, each with its own env and globals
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
		// the stand-in newProject places, built before m.Run starts the time limit
		warmedStandIn = standin.Warm()
		// doctor measures the build caches it names; here none exists, so it
		// walks nothing, where the machine's holds millions of entries.
		// A doctor test that wants a real cache sets its own variable to a
		// folder it made, with t.Setenv.
		for k, v := range map[string]string{
			"SKEIN_CLAUDE": claudeStandIn, "SKEIN_CSWAP_DIR": tmp + "/no-switcher", isolate.FolderVars().Config: tmp,
			"GOCACHE": tmp + "/no-gocache", "GOMODCACHE": tmp + "/no-modcache",
			"GOLANGCI_LINT_CACHE": tmp + "/no-lint-cache",
		} {
			if err := os.Setenv(k, v); err != nil {
				panic(err)
			}
		}
		// the launchers and the runtime, as cmd/skein's wire registers them (#787, #782 to #784)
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
	for _, k := range []string{"SKEIN_AGENT", "SKEIN_FLEET", "SKEIN_KIND", "SKEIN_CONFIG", "SKEIN_START_ID"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Errorf("%s=%s reaches the commands", k, v)
		}
	}
}

// warmedStandIn is the stand-in TestMain built before the tests, empty when
// its build failed or it built none.
var warmedStandIn string //nolint:gochecknoglobals // set once by TestMain, before any test

// The stand-in newProject places is built before the tests start, so the
// first test to call newProject does not pay a build of 8 to 12 s at load on
// its own clock, where ten shuffled runs of it are held to the time they
// are given.
//
// What it costs when this fails: whichever park or fleet test runs first
// takes the build, reads as a 12 s test on CI, and runs out of its time
// under load.
func TestTheStandInIsBuiltBeforeTheTests(t *testing.T) {
	t.Parallel()
	if warmedStandIn == "" {
		t.Error("TestMain built no stand-in before the tests")
	}
}

// tests is the package's own setup and then its tests, run inside Main's
// isolation as m.Run is: what it sets in the environment is the tests'.
type tests func() int

// Run runs them.
func (f tests) Run() int { return f() }

// book is the events the tests send, kept in memory under each state
// folder.
var book eventbook.Book //nolint:gochecknoglobals // the tests' one event source, read by wiredEvents

// wiredEvents is the build's event source, as cmd/skein wires it, reading
// the rows of the test's EngineReads. A test that sets none has an Engine
// that holds a row for every event the book keeps under the state folder.
func wiredEvents(state string) spec.EventSource {
	if EngineReads == nil {
		return book.Source(state)
	}
	return statusread.Events{State: state, List: Engine.List, Reads: EngineReads}
}
