package acceptance

// flagRow is one line of the flag matrix: a command and the flags it is run
// with, the machine it runs on, and what must come back. The table holds the
// flags in one place, so a command thinned later is held by rows and not by
// memory; flags_run_test.go runs every row through the one built binary
// (clitest), each in a folder and a home of its own, side by side (ruling 83).
//
// code is one of the codes skein's table holds (internal/kernel/ending). stdout and
// stderr are words each must contain. wrote is every file the run leaves in
// its folder that the row did not lay out, by path under it: a dry run
// (R1) names none, and fails if it writes one. flags names the flags the row
// exercises, each of which must be in args; a row that exercises none holds
// nothing and fails, unless acts says what it holds is the command run bare.
type flagRow struct {
	name   string
	args   []string
	env    map[string]string
	stdin  string
	files  map[string]string // laid out under the folder before the run
	code   int
	stdout []string
	stderr []string
	wrote  []string
	flags  []string
	acts   bool // the row holds that the command acts as typed, with no flag for it
	engine bool // an Engine of the row's own, for a command that reads the ledger
	alone  bool // a skein with no skein-engine beside it, so none can start
}

// flagRows is the matrix. This table is the type and its runner, and holds no
// command's rows.
var flagRows = []flagRow{}
