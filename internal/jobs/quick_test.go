package jobs

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/machine"
)

// Quick holds a go test of at most the job's named packages, and nothing that
// reaches the tree or loads the machine for long.
//
// What it costs when this fails: a heavy run takes no slot and loads the
// machine, or a quick one queues for minutes.
func TestQuickIsAFewPackagesOfGoTest(t *testing.T) {
	t.Parallel()
	j := machine.Job{QuickPackages: 3}
	for _, c := range []struct {
		cmd  string
		want bool
	}{
		{"go test ./internal/jobs", true},
		{"go test -count=1 -run TestX ./internal/jobs ./internal/machine", true},
		{"go test -run Foo -timeout 60s ./a ./b ./c", true},
		{"GOFLAGS=-p=2 go test ./a", true},
		{"/usr/local/go/bin/go test ./a ./b", true},
		{"go test ./a ./b ./c ./d", false},
		{"go test ./...", false},
		{"go test ./internal/...", false},
		{"go test", false},
		{"go test -race ./a", false},
		{"go test -fuzz=F ./a", false},
		{"go test -bench . ./a", false},
		{"go build ./a", false},
		{"make check", false},
		{"go test ./a -args ./b ./c ./d ./e", true},
	} {
		if got := Quick(j, strings.Fields(c.cmd)); got != c.want {
			t.Errorf("Quick(%q) = %v, want %v", c.cmd, got, c.want)
		}
	}
	if Quick(machine.Job{}, strings.Fields("go test ./a")) {
		t.Error("a job with no quick_packages has no quick run")
	}
}
