package jobs

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/roster"
)

// A job's rule holds a Windows program whether the rule or the line writes
// its .exe.
//
// What it costs when this fails: a heavy run starts beside another with no
// slot, because one of the two said go.exe.
func TestARuleHoldsAProgramWithOrWithoutItsExe(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rule, line string
		want       bool
	}{
		{"Bash(go test *)", "go.exe test ./...", true},
		{"Bash(go.exe test *)", "go.exe test ./...", true},
		{"Bash(go.exe test *)", "go test ./...", true},
		{"Bash(go.exe:*)", "go.exe build", true},
		{"Bash(*/Python312/python* *)", "C:/Python312/python.exe -m pytest", true},
		{"Bash(go.exe test *)", "go.exe vet ./...", false},
		{"Bash(go.exe:*)", "gofmt.exe -l .", false},
	} {
		cmds, err := gate.Commands(c.line)
		if err != nil || len(cmds) != 1 {
			t.Fatalf("%q reads as %q (%v), want one command", c.line, cmds, err)
		}
		if got := Rule(c.rule, cmds[0]); got != c.want {
			t.Errorf("%s on %q: %v, want %v", c.rule, c.line, got, c.want)
		}
	}
}

// A rule that holds a program holds it in any case, and the words after it
// keep theirs. One that frees a command, or takes it as proof, names its
// program as it is written.
//
// What it costs when this fails: a heavy run or a denied kill goes out where
// the system finds a program in any case, or a run is freed or taken as proof
// by a rule that names another program.
func TestARuleHoldsAProgramInAnyCaseAndFreesItAsWritten(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rule, line  string
		held, freed bool
	}{
		{"Bash(go test *)", "go test ./...", true, true},
		{"Bash(go test *)", "GO test ./...", true, false},
		{"Bash(go test *)", "Go.EXE test ./...", true, false},
		{"Bash(Hub:*)", "hub clone x", true, false},
		{"Bash(*go test*-race*)", "C:/Go/bin/GO test -race ./x", true, false},
		{"Bash(make Race*)", "MAKE Race", true, false},
		{"Bash(make Race*)", "make race", false, false},
		{"Bash(go test *)", "GO vet ./...", false, false},
		{"Read(*)", "GO test", false, false},
	} {
		cmds, err := gate.Commands(c.line)
		if err != nil || len(cmds) != 1 {
			t.Fatalf("%q reads as %q (%v), want one command", c.line, cmds, err)
		}
		if held, freed := Holds(c.rule, cmds[0]), Rule(c.rule, cmds[0]); held != c.held || freed != c.freed {
			t.Errorf("%s on %q: held %v, freed %v, want %v and %v", c.rule, c.line, held, freed, c.held, c.freed)
		}
	}
	j := roster.Job{Slots: 1, Commands: []string{"Bash(go test *)"}, Except: []string{"Bash(go test -run *)"},
		Proves: map[string][]string{"tests": {"Bash(go test *)"}}}
	all := map[string]roster.Job{"heavy-test": j}
	for line, want := range map[string]int{"GO test ./...": 1, "go test -run X": 0, "GO test -run X": 1, "GO test ./Shop && (": 1} {
		if got := Needs(all, line); len(got) != want {
			t.Errorf("%q needs %v, want %d", line, got, want)
		}
	}
	if got, no := Proves(j, []string{"go", "test", "./..."}), Proves(j, []string{"GO", "test", "./..."}); got != "tests" || no != "" {
		t.Errorf("go test proves %q and GO test %q, want tests and nothing", got, no)
	}
}
