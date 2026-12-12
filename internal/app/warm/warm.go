// Package warm is a repo's setup step in an agent's worktree: whether the
// folders it makes (an install) still match the files they come from, and
// how they are made again when they do not: the step run under its job,
// with the paths it excludes (a tool's cache) set aside and put back. Every
// program word is the roster's (Step); the files are internal/facts/warmed's.
package warm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/warmed"
)

// A Step is a repo's setup step as the roster declares it
// (formation.Setup, field for field, so one converts to the other): the
// command, the files hashed, the folders kept, its job, the commands the
// hook holds to the hash, the roster's reason, and the paths inside the
// folders that are no part of the install.
type Step struct {
	Run, Inputs, Outputs []string
	Job                  string
	Refuse               []string
	Why                  string
	Exclude              []string
}

// What a plan does.
type What int

// Current needs nothing; Run runs the step.
const (
	Current What = iota
	Run
)

// A Plan is what warm does in one worktree.
type Plan struct {
	What What
	// Root is the worktree, Repo its owner/name and Hash its inputs' key.
	Root, Repo, Hash string
	Step             Step
	// Record is where the worktree's record is written.
	Record string
	// Again is a run asked for whatever the record says.
	Again bool
}

// Decide is the plan for the worktree at root: Current while the record
// holds the inputs' hash and each output's time, and Run otherwise, or
// with again.
func Decide(root, repo, recordFile string, step Step, again bool) (Plan, error) {
	hash, err := warmed.Hash(root, step.Inputs)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{What: Run, Root: root, Repo: repo, Hash: hash, Step: step, Record: recordFile, Again: again}
	if again {
		return p, nil
	}
	rec, ok, err := warmed.Read(recordFile)
	if err != nil {
		return Plan{}, err
	}
	if ok && warmed.Holds(rec, root, hash, step.Outputs) {
		p.What = Current
	}
	return p, nil
}

// Short is a hash as a line says it.
func Short(hash string) string { return hash[:min(12, len(hash))] }

// Line is what the plan does, in a line.
func (p Plan) Line() string {
	outs := strings.Join(p.Step.Outputs, ", ")
	if p.What == Current {
		return fmt.Sprintf("%s is current: made from inputs %s (%s)", outs, Short(p.Hash), strings.Join(p.Step.Inputs, ", "))
	}
	kept := ""
	if len(p.Step.Exclude) > 0 {
		kept = ", keeping " + strings.Join(p.Step.Exclude, ", ") + " as they are"
	}
	return fmt.Sprintf("run %s in %s under skein job %s, for inputs %s, to make %s%s", strings.Join(p.Step.Run, " "), p.Root, p.Step.Job, Short(p.Hash), outs, kept)
}

// A Runner runs argv in dir under job's slot, and is its exit code.
type Runner func(ctx context.Context, dir, job string, argv []string) (int, error)

// Apply does p: the step runs with the excluded paths set aside and put
// back, so it never removes or overwrites one. The record is written last,
// so a step that fails leaves none.
func Apply(ctx context.Context, p Plan, run Runner, now func() time.Time) (string, error) {
	if p.What == Current {
		return p.Line(), nil
	}
	restore, err := warmed.SetAside(p.Root, p.Step.Exclude)
	if err != nil {
		return "", fmt.Errorf("%w, so %s did not run", err, strings.Join(p.Step.Run, " "))
	}
	code, err := run(ctx, p.Root, p.Step.Job, p.Step.Run)
	if err = errors.Join(err, restore()); err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("%s ended %d: the outputs are as it left them, and no record is written", strings.Join(p.Step.Run, " "), code)
	}
	if err := warmed.Write(p.Record, p.Hash, now(), p.Root, p.Step.Outputs); err != nil {
		return "", fmt.Errorf("%s: %w", strings.Join(p.Step.Run, " "), err)
	}
	return p.Line(), nil
}
