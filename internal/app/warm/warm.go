// Package warm is a repo's setup step in an agent's worktree: whether the
// folders it makes (an install) still match the files they come from, and
// how they are made again when they do not: cloned from the warm install
// kept for that hash, or the step run under its job, after which its
// folders are kept for the next worktree. Every program word is the
// roster's (Step); the files are internal/facts/warmed's, and
// the clone is the spec.Cloner handed in.
package warm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Step is a repo's setup step as the roster declares it
// (formation.Setup, field for field, so one converts to the other): the
// command, the files hashed, the folders kept, its job, the commands the
// hook holds to the hash and the roster's reason.
type Step struct {
	Run, Inputs, Outputs []string
	Job                  string
	Refuse               []string
	Why                  string
}

// What a plan does.
type What int

// Current needs nothing; Clone clones the template; Run runs the step.
const (
	Current What = iota
	Clone
	Run
)

// A Plan is what warm does in one worktree.
type Plan struct {
	What What
	// Root is the worktree, Repo its owner/name, Hash its inputs' key,
	// Template that key's warm install and State skein's state folder.
	Root, Repo, Hash, Template, State string
	Step                              Step
	// Record is where the worktree's record is written.
	Record string
	// Again is a run asked for whatever the record says.
	Again bool
}

// Decide is the plan for the worktree at root: Current while the record
// holds the inputs' hash and each output's time, Clone where the
// template for the hash is whole, and Run otherwise, or with again.
func Decide(state, root, repo, recordFile string, step Step, again bool) (Plan, error) {
	hash, err := warmed.Hash(root, step.Inputs)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{What: Run, Root: root, Repo: repo, Hash: hash, Template: warmed.Template(state, repo, hash), State: state, Step: step, Record: recordFile, Again: again}
	if again {
		return p, nil
	}
	rec, ok, err := warmed.Read(recordFile)
	if err != nil {
		return Plan{}, err
	}
	switch {
	case ok && warmed.Holds(rec, root, hash, step.Outputs):
		p.What = Current
	case warmed.Whole(p.Template):
		p.What = Clone
	}
	return p, nil
}

// Short is a hash as a line says it.
func Short(hash string) string { return hash[:min(12, len(hash))] }

// Line is what the plan does, in a line.
func (p Plan) Line() string {
	outs := strings.Join(p.Step.Outputs, ", ")
	switch p.What {
	case Current:
		return fmt.Sprintf("%s is current: made from inputs %s (%s)", outs, Short(p.Hash), strings.Join(p.Step.Inputs, ", "))
	case Clone:
		return fmt.Sprintf("clone %s from the warm install for inputs %s, in place of what is there", outs, Short(p.Hash))
	case Run:
	}
	return fmt.Sprintf("run %s in %s under skein job %s, for inputs %s, then keep %s as their warm install", strings.Join(p.Step.Run, " "), p.Root, p.Step.Job, Short(p.Hash), outs)
}

// A Runner runs argv in dir under job's slot, and is its exit code.
type Runner func(ctx context.Context, dir, job string, argv []string) (int, error)

// Apply does p: a clone that the disk can't make runs the step instead.
// After a run, the outputs are kept as the hash's warm install unless
// one is there or the disk can't clone. The record is written last, so
// a step that fails leaves none.
func Apply(ctx context.Context, p Plan, c spec.Cloner, run Runner, now func() time.Time) (string, error) {
	if p.What == Current {
		return p.Line(), nil
	}
	said := ""
	if p.What == Clone {
		err := warmed.CloneIn(ctx, c, p.Template, p.Root, p.Step.Outputs)
		if err != nil && !errors.Is(err, spec.ErrNoClone) {
			return "", err
		}
		if err == nil {
			said = p.Line()
		}
	}
	if said == "" {
		p.What = Run
		code, err := run(ctx, p.Root, p.Step.Job, p.Step.Run)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fmt.Errorf("%s ended %d: the outputs are as it left them, and no warm install is kept", strings.Join(p.Step.Run, " "), code)
		}
		said = p.Line() + "; " + keep(ctx, p, c, now())
	}
	if err := warmed.Write(p.Record, p.Hash, now(), p.Root, p.Step.Outputs); err != nil {
		return "", fmt.Errorf("%s: %w", strings.Join(p.Step.Run, " "), err)
	}
	return said, nil
}

// keep makes the outputs the hash's warm install, and says how it went:
// one already whole is left, and a disk that can't clone keeps none.
func keep(ctx context.Context, p Plan, c spec.Cloner, now time.Time) string {
	if warmed.Whole(p.Template) && !p.Again {
		return "the warm install for these inputs is kept already"
	}
	switch err := warmed.Keep(ctx, c, p.Root, p.Template, p.Hash, p.Step.Outputs); {
	case errors.Is(err, spec.ErrNoClone):
		return "no warm install kept: this disk makes no copy-on-write clone, so each worktree runs the step itself"
	case err != nil:
		return fmt.Sprintf("no warm install kept: %v", err)
	}
	said := "kept as the warm install for inputs " + Short(p.Hash)
	// a warm install no worktree has used for a day goes, so the disk holds
	// one a hash in use
	if n, err := warmed.Drop(p.State, p.Repo, now.Add(-DropAfter)); err == nil && n > 0 {
		said += fmt.Sprintf("; %d warm install(s) no worktree records, kept over %s ago, removed", n, DropAfter)
	}
	return said
}

// DropAfter is how long a warm install no worktree records is kept.
const DropAfter = 24 * time.Hour
