package jobs

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A job's quick rules are its quick runs, less those a quick_except names,
// each read as one simple command: a chain with a quick run in it is not one.
// With quick set, quick_packages counts nothing.
//
// What it costs when this fails: a heavy run takes no slot and loads the
// machine, or a quick one queues for minutes.
func TestQuickIsWhatTheJobsRulesName(t *testing.T) {
	t.Parallel()
	j := roster.Job{QuickPackages: 3, Quick: []string{"Bash(npm test -- *)", "Bash(cargo test *)"}, QuickExcept: []string{"Bash(npm *--all*)", "Bash(cargo test)"}}
	for _, c := range []struct {
		argv []string
		want bool
	}{
		{[]string{"npm", "test", "--", "a.test.ts"}, true},
		{[]string{"cargo", "test", "one"}, true},
		{[]string{"sh", "-c", "npm test -- a.test.ts"}, true},
		{[]string{"npm", "test", "--", "--all"}, false},
		{[]string{"cargo", "test"}, false},
		{[]string{"npm", "run", "gates"}, false},
		{[]string{"sh", "-c", "npm test -- a.test.ts && npm run gates"}, false},
		{[]string{"sh", "-c", "cd ../x && npm test -- a.test.ts"}, false},
		{[]string{"go", "test", "./a"}, false}, // quick_packages would hold it
	} {
		if got := Quick(j, c.argv); got != c.want {
			t.Errorf("Quick(%q) = %v, want %v", c.argv, got, c.want)
		}
	}
}

// quick_packages, read until v0.7, holds a go test of at most the job's named
// packages, and nothing that reaches the tree or loads the machine for long.
//
// What it costs when this fails: a heavy run takes no slot and loads the
// machine, or a quick one queues for minutes.
func TestQuickPackagesIsAFewPackagesOfGoTest(t *testing.T) {
	t.Parallel()
	j := roster.Job{QuickPackages: 3}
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
	if Quick(roster.Job{}, strings.Fields("go test ./a")) {
		t.Error("a job with no quick and no quick_packages has a quick run")
	}
}
