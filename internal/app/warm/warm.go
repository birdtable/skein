// Package warm is a repo's setup step in an agent's worktree: whether it
// is due, by the worktree's record of its last run and the hash of the
// files it names, and its run under its job, recorded. skein keeps nothing
// the step makes. Every program word is the roster's (Step); the record is
// internal/facts/warmed's.
package warm

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/warmed"
)

// A Step is a repo's setup step as the roster declares it
// (formation.Setup, field for field, so one converts to the other): the
// command, its job, when it runs, the files whose change runs it again and
// the environment it is given.
type Step struct {
	Run    []string
	Job    string
	When   []string
	Inputs []string
	Env    map[string]string
}

// on is whether the step runs at w, "create" or "change".
func (s Step) on(w string) bool { return slices.Contains(s.When, w) }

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
	// Record is where the worktree's record is written, and Last its last
	// run, nil where it has none.
	Record string
	Last   *warmed.Record
	// Since is when a run under way here began, zero where none is.
	Since time.Time
	// Why is why the step runs: never in this worktree, its last run
	// failed, its inputs changed, or asked again.
	Why string
	// Notify, where set, tells the agent and its lead of a run that failed.
	Notify func(ctx context.Context, text string) error
}

// Decide is the plan for the worktree at root. The step runs with again;
// in a worktree it has never run in; after a run that failed; and, where
// it runs on change, once the inputs' hash differs from its last run's.
// A step that runs only on change, in a worktree with no run, runs too: it
// has nothing to compare with.
func Decide(root, repo, recordFile string, step Step, again bool) (Plan, error) {
	hash, err := warmed.Hash(root, step.Inputs)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{What: Run, Root: root, Repo: repo, Hash: hash, Step: step, Record: recordFile}
	rec, ok, err := warmed.Read(recordFile)
	if err != nil {
		return Plan{}, err
	}
	if ok {
		p.Last = &rec
	}
	if at, on := warmed.Running(recordFile); on {
		p.Since = at
	}
	switch {
	case again:
		p.Why = "asked again"
	case !ok:
		p.Why = "it has not run in this worktree"
	case rec.Code != 0:
		p.Why = fmt.Sprintf("its last run ended %d", rec.Code)
	case step.on("change") && rec.Hash != hash:
		p.Why = "its inputs changed (" + strings.Join(step.Inputs, ", ") + ")"
	default:
		p.What = Current
	}
	return p, nil
}

// Short is a hash as a line says it.
func Short(hash string) string { return hash[:min(12, len(hash))] }

// Line is what the plan does, in a line.
func (p Plan) Line() string {
	run := strings.Join(p.Step.Run, " ")
	if p.What == Current {
		return fmt.Sprintf("%s is not due: it ran at %s and ended 0%s", run, p.Last.Ran.Format(time.RFC3339), p.inputs())
	}
	env := ""
	if len(p.Step.Env) > 0 {
		env = " with " + strings.Join(slices.Sorted(maps.Keys(p.Step.Env)), ", ") + " set"
	}
	return fmt.Sprintf("run %s in %s under skein job %s%s: %s", run, p.Root, p.Step.Job, env, p.Why)
}

// inputs is the inputs' hash as a line says it, "" for a step with none.
func (p Plan) inputs() string {
	if len(p.Step.Inputs) == 0 {
		return ""
	}
	return fmt.Sprintf(", for inputs %s (%s)", Short(p.Hash), strings.Join(p.Step.Inputs, ", "))
}

// A Runner runs argv in dir under job's slot with env set, and is its exit
// code.
type Runner func(ctx context.Context, dir, job string, argv []string, env map[string]string) (int, error)

// Apply does p and records the run, whatever its exit code: a run that
// failed is due again. A Runner's error records nothing. The run is marked
// under way while it runs, and a run marked under way already is not
// started again unless again was asked.
func Apply(ctx context.Context, p Plan, run Runner, now func() time.Time, again bool) (string, error) {
	if p.What == Current {
		return p.Line(), nil
	}
	if !p.Since.IsZero() && !again {
		return "", fmt.Errorf("%s is running in this worktree since %s, started beside its session: wait for it, or run skein warm --again --apply should it have died", strings.Join(p.Step.Run, " "), p.Since.Format(time.RFC3339))
	}
	if err := warmed.MarkRunning(p.Record, now()); err != nil {
		return "", err
	}
	code, err := run(ctx, p.Root, p.Step.Job, p.Step.Run, p.Step.Env)
	err = errors.Join(err, warmed.DoneRunning(p.Record))
	if err != nil {
		return "", err
	}
	rec := warmed.Record{Hash: p.Hash, Ran: now(), Code: code, Dir: p.Root, Job: p.Step.Job}
	if err := warmed.Write(p.Record, rec); err != nil {
		return "", err
	}
	if code != 0 {
		failed := Failure(p.Step.Run, rec)
		if p.Notify != nil {
			if err := p.Notify(ctx, "setup failed: "+failed); err != nil {
				failed += "; the notes to the agent and its lead were not sent: " + err.Error()
			}
		}
		return "", errors.New("setup failed: " + failed)
	}
	return p.Line(), nil
}

// Enter moves into dir with chdir and sets env with setenv, in sorted
// order: the held command takes its process's folder and environment
// whole, so skein warm sets the step's in its own process, which runs
// nothing after the step.
func Enter(dir string, env map[string]string, chdir func(string) error, setenv func(key, value string) error) error {
	if err := chdir(dir); err != nil {
		return err
	}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if err := setenv(k, env[k]); err != nil {
			return err
		}
	}
	return nil
}

// Failure is a failed run in words, for the start it holds, the notes and
// the command's own line: what ended how, in which job's run, where, and
// what frees the agent's next start.
func Failure(run []string, rec warmed.Record) string {
	return fmt.Sprintf("%s ended %d in skein job %s, run %s, in %s. The agent's next start is held until a person runs skein warm --apply there and it ends 0",
		strings.Join(run, " "), rec.Code, rec.Job, rec.ID(), rec.Dir)
}
