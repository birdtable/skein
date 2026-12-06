package main

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// The binary wires git's hook reader, so doctor reads each agent's repo's
// hooks (#415): a build with none wired reads none, and says nothing.
//
// What it costs when this fails: doctor is silent about a hook that sends
// every agent to --no-verify, on every machine.
func TestTheBinaryWiresTheHookReader(t *testing.T) {
	if _, err := spec.WiredHooks(); err != nil {
		t.Errorf("the hook reader is not wired: %v", err)
	}
}

// The binary's worktree add asks the main clone's config first (#3518).
//
// What it costs when this fails: a filter an agent writes into the main
// clone runs on the next agent's worktree add.
func TestTheBinaryRefusesACheckoutConfigBeforeAWorktreeAdd(t *testing.T) {
	t.Parallel()
	// the recorded write  holds the adapter's own
	e, ok := cmd.GitWrite.(interface{ Unwrap() workspace.GitWrite })
	if !ok {
		t.Fatalf("the git write is not recorded: %#v", cmd.GitWrite)
	}
	w, ok := e.Unwrap().(git.Writer)
	if !ok || w.Refuse == nil {
		t.Errorf("the worktree add is wired with no check: %#v", cmd.GitWrite)
	}
}
