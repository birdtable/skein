// Command gitfake is a stand-in git with two steps of its own, placed by
// these tests through go-testkit's fake, on every system alike.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/birdtable/go-testkit/fake"
)

func main() {
	fake.Main(map[string]func(string, []string) (int, bool){"calllog": calllog, "trap": trap})
}

// calllog adds the run to the file at path: GIT_OPTIONAL_LOCKS as it was
// given, then the arguments.
func calllog(path string, args []string) (int, bool) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 1, true
	}
	defer f.Close()
	if _, err := fmt.Fprintln(f, os.Getenv("GIT_OPTIONAL_LOCKS")+" "+strings.Join(args, " ")); err != nil {
		return 1, true
	}
	return 0, false
}

// trap has a SIGTERM write "term" to mark and end the stand-in, as a git
// that removes its locks does, and goes on with the next step.
func trap(mark string, _ []string) (int, bool) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGTERM)
	go func() {
		<-c
		if err := os.WriteFile(mark, []byte("term"), 0o600); err != nil {
			os.Exit(1)
		}
		os.Exit(143)
	}()
	return 0, false
}
