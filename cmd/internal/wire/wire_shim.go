package wire

// The forge program's shim on an agent's PATH: a link named for the
// forge's program that starts this binary, which counts the call and runs
// the real program.

import (
	"os"
	"path/filepath"

	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireShim() {
	c := shim.CLI{Skein: program.Skein, Terminal: func() bool {
		return isTerminal(os.Stdout) //nolint:forbidigo // cli.errors.3: asks whether the stream is a terminal and writes nothing
	}}
	if d, err := readDirs(); err == nil { // folders not read keep no read
		c.Kept = keptReads(d, program.Getenv)
	}
	spec.Wired.SetForgeCLI(c)
}

// keptReads is the folder where the agent getenv names keeps what its gh api
// reads answered: gh-reads in its own TMPDIR in d. The answers are a cache,
// and may be a private repo's, so they go with the agent's folder and no
// other agent is given them. "" where no agent is named: nothing is kept.
func keptReads(d paths.Dirs, getenv func(string) string) string {
	tmp, err := d.Tmp(getenv("SKEIN_PROJECT"), getenv("SKEIN_AGENT"))
	if err != nil {
		return ""
	}
	return filepath.Join(tmp, "gh-reads")
}

// isTerminal is whether f is a terminal, as go-console reads it: with no
// variable to go by, only a terminal has a width.
func isTerminal(f *os.File) bool {
	return ui.Detect(f, f, f, nil, ui.EnvRules{}).Width > 0
}

// AsShim is args as skein forge's when the binary was started through the
// shim's link, and args as they are otherwise.
func AsShim(args []string) []string {
	if len(args) == 0 || !shim.Started(args[0]) {
		return args
	}
	return append([]string{args[0], names.Forge, "--"}, args[1:]...)
}
