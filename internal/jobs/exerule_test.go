package jobs

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/gate"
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
