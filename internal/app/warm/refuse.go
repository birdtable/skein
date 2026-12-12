package warm

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Made is whether project's agent has made a repo's setup outputs through
// skein warm: the hook holds a worktree to its inputs' hash only then, and
// a shell call of an agent that has not pays one stat.
func Made(d paths.Dirs, project, agent string) bool {
	dir, err := d.Agent(project, agent)
	return err == nil && warmed.Seen(dir)
}

// Refusal is the hook's deny reason for matched, a command step's refuse
// rules name, run in the worktree holding cwd: while its outputs are
// current, the roster's why and when they were made; while they are not,
// skein warm, which clones or runs the step under its job. It is "" where
// a reading fails (an input, the record), and the command goes through:
// the hook fails open (R9).
func Refusal(d paths.Dirs, project, agent, cwd, repo string, step formation.Setup, matched string) string {
	root, ok := warmed.Top(cwd)
	if !ok {
		return ""
	}
	dir, err := d.Agent(project, agent)
	if err != nil {
		return ""
	}
	p, err := Decide(d.State, root, repo, warmed.RecordFile(dir, repo), step, false)
	if err != nil {
		return ""
	}
	outs := strings.Join(step.Outputs, ", ")
	if p.What != Current {
		return fmt.Sprintf("skein: %s was not made from the inputs %s hold now (%s). Run skein warm --apply: it %s, and records the inputs, where %s would not",
			outs, strings.Join(step.Inputs, ", "), Short(p.Hash), p.Line(), matched)
	}
	rec, _, err := warmed.Read(p.Record)
	if err != nil {
		return ""
	}
	why := strings.TrimSuffix(strings.TrimSpace(step.Why), ".")
	if why != "" {
		why += ". "
	}
	return fmt.Sprintf("skein: %s%s is current: made at %s from inputs %s (%s), which have not changed, so %s would make it again for nothing. skein warm --again --apply makes it again, should it be broken",
		why, outs, rec.Made.Format(time.RFC3339), Short(p.Hash), strings.Join(step.Inputs, ", "), matched)
}

// Need is the brief's setup line for the worktree at root: what skein warm
// would do there, while its outputs are not current, and "" while they are
// or a reading fails.
func Need(d paths.Dirs, project, agent, root, repo string, step formation.Setup) string {
	dir, err := d.Agent(project, agent)
	if err != nil {
		return ""
	}
	p, err := Decide(d.State, root, repo, warmed.RecordFile(dir, repo), step, false)
	if err != nil || p.What == Current {
		return ""
	}
	return fmt.Sprintf("%s is not current for its inputs (%s). Before your first gate, run skein warm --apply: it will %s. An install by hand is not recorded, and once skein warm has made it the hook holds a reinstall to the inputs",
		strings.Join(step.Outputs, ", "), strings.Join(step.Inputs, ", "), p.Line())
}
