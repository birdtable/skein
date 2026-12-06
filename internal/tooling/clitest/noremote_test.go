package clitest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// fatalCase is a case whose Fatalf is recorded and ends only its own
// goroutine, so cases run side by side can each fail on their own.
type fatalCase struct {
	testing.TB
	mu    sync.Mutex
	fatal []string
}

func (c *fatalCase) Helper() {}
func (c *fatalCase) Fatalf(format string, args ...any) {
	c.mu.Lock()
	c.fatal = append(c.fatal, fmt.Sprintf(format, args...))
	c.mu.Unlock()
	runtime.Goexit()
}

// #3609: cases run side by side on one HOME each write its .gitconfig at
// their first run. The second waits for the first and finds the file, so
// git's config lock never refuses one, and the file holds one rewrite.
//
// What it costs when this fails: TestTwoCasesGivenOneHomeAreToldItsName,
// and any acceptance case given a shared HOME, fails about 1 run in 10
// with "could not lock config file", by which case's git ran first.
func TestCasesSideBySideOnOneHomeWriteItsGitconfigOnce(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	c := &fatalCase{TB: t}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { noRemote(c, home) })
	}
	wg.Wait()
	if len(c.fatal) != 0 {
		t.Errorf("a case writing home's .gitconfig beside another was refused: %q", c.fatal)
	}
	b, err := os.ReadFile(filepath.Join(home, ".gitconfig"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "insteadOf"); n != 1 {
		t.Errorf("home's .gitconfig holds %d rewrites, want 1:\n%s", n, b)
	}
}
