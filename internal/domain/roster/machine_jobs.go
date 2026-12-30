package roster

// [jobs.<name>] and [pools.<name>]: the machine's slots, their checks, and
// how many cores a run of one may use.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Job is one [jobs.<name>]: how many may run at once, machine-wide, and the
// commands, in Claude's permission-rule form, that need a slot. With
// no commands, only skein job <name> -- … takes a slot, as make check takes
// [jobs.check]'s, and the hook sends nothing to it.
type Job struct {
	Slots    int      `toml:"slots"`
	Commands []string `toml:"commands"`
	// First are the kinds or agents whose runs go ahead of every other
	// waiting for the slot; unset is ["e2e"], the proof of record.
	First []string `toml:"first"`
	// Except are permission-rule patterns, as Commands are, that this job
	// leaves out: a command one matches takes no slot of this job, though a
	// command pattern does. Unset, nothing is left out.
	Except []string `toml:"except"`
	// Examples are command lines as an agent types them ("npm run
	// gates:fast", "make race") that check and doctor test every job's
	// commands and except against, to show what each catches: skein reads
	// no tool's file for them. Unset, nothing is listed.
	Examples []string `toml:"examples"`
	// StallAfter is how long a holder's run may use no CPU time before skein
	// job, the stall and wait round and the holder's lead read it as stalled. Unset is
	// DefaultStallAfter.
	StallAfter string `toml:"stall_after"`
	// Cores is how many cores one run of this job may use: skein job hands
	// it to the run as SKEIN_CORES (spec.EnvCores) alone, so a slot is a
	// count of cores and not a count of runs that each take the whole
	// machine; Env says what a tool takes from it. Unset (0) leaves the run
	// its own choice, with no SKEIN_CORES. CoreErrors holds slots x cores
	// under the machine's cores less JobCoreReserve.
	Cores int `toml:"cores"`
	// Memory is how much memory a run of this job needs free before it
	// starts, a size: while less is free, and another run holds a slot, it
	// waits. Unset, it is the most its last runs used, and a job with none
	// kept does not wait on memory.
	Memory string `toml:"memory"`
	// Env is what a run of this job has set in its environment beside
	// SKEIN_CORES, each value's ${NAME} read from the environment the run
	// is given, so GOMAXPROCS = "${SKEIN_CORES}" keeps go to the job's
	// cores. skein sets no tool's variable of its own. Unset, nothing.
	Env map[string]string `toml:"env"`
	// Own are the commands, as Commands are, that take a slot themselves,
	// through a skein job of their own: one needs no wrapper from any job,
	// and wrapped it would hold a slot while it waits for another, so the
	// hook lets it through bare and refuses it wrapped. Unset, none does.
	Own []string `toml:"own"`
	// Quick are the commands, as Commands are, that skein job runs at once
	// and with no slot, beside whatever holds them: seconds of CPU, for
	// which a queue costs minutes. QuickExcept are those of them that wait
	// for a slot all the same. Unset, every run waits.
	Quick       []string `toml:"quick"`
	QuickExcept []string `toml:"quick_except"`
	// QuickPackages is Quick as it was, read until v0.7 where Quick is unset
	// (goingKeys says so): the most packages a go test run may name and
	// still take no slot.
	QuickPackages int `toml:"quick_packages"`
	// Shell runs every command of this job through the caller's $SHELL,
	// interactive, so the functions its startup files define apply, and
	// their aliases do not (skein job --shell does it for one run). Unset, the command's program runs itself.
	Shell bool `toml:"shell"`
	// SignalsOutside lets this job's commands signal any process of the
	// user's, for one that has to (a restart, a deploy). Unset, a command
	// can signal only what its own run started (spec.SignalBlock).
	SignalsOutside bool `toml:"signals_outside"`
	// Pool is the [pools.<name>] that holds this job's slots, "" for a job
	// with slots of its own. BuildMachine sets it, and Slots to the
	// pool's; machine.toml leaves slots unset on a pooled job.
	Pool string `toml:"-"`
	// Proves are the tiers a run of this job proves of the tree it ran on,
	// each with the permission-rule patterns, as Commands are, of the
	// commands that count: a run of one that exits 0 on a clean worktree is
	// that tier's proof of its tree (skein proven --tier), and a second run
	// of the same command on a proven tree does not run. Unset, no run of
	// the job proves anything.
	Proves map[string][]string `toml:"proves"`
}

// DefaultStallAfter is a job's stall_after when machine.toml leaves it unset.
const DefaultStallAfter = 30 * time.Minute

// Stall is the job's stall_after, DefaultStallAfter when unset or not a time
// (checkJobs says which).
func (j Job) Stall() time.Duration {
	if d, err := time.ParseDuration(j.StallAfter); err == nil && d > 0 {
		return d
	}
	return DefaultStallAfter
}

// Queue is the name of the slots and the queue the job named name waits
// in: its pool's, or its own.
func (j Job) Queue(name string) string {
	if j.Pool != "" {
		return j.Pool
	}
	return name
}

// Pool is one [pools.<name>]: how many runs of its jobs may run at once,
// together, machine-wide, and the jobs that share them, in one queue
// .
type Pool struct {
	Slots int      `toml:"slots"`
	Jobs  []string `toml:"jobs"`
}

// JobSlots is each queue's slot count, by the name its slots are under: a
// job's own, or its pool's once for all of the pool's jobs, so a
// holder of a pool's slot is counted once.
func (c Machine) JobSlots() map[string]int {
	out := make(map[string]int, len(c.Jobs))
	for name, j := range c.Jobs {
		out[j.Queue(name)] = j.Slots
	}
	return out
}

// checkJobs is what is wrong with [jobs] and [pools]: what checkPools says,
// a job in no pool with a slot count under 1, and what is wrong with each
// job's own keys.
func (c Machine) checkJobs() []error {
	errs, in := c.checkPools()
	for name, j := range c.Jobs {
		if j.Slots < 1 && in[name] == "" {
			errs = append(errs, fmt.Errorf("jobs.%s: slots is %d, and at least 1 has to run", name, j.Slots))
		}
		errs = append(errs, j.check(name)...)
	}
	return errs
}

// check is what is wrong with the keys of j, the job name, its slots aside:
// an except on a job with no commands to leave anything out of, a rule that
// is no Bash(...) one, and a count, a time or an example that is none.
func (j Job) check(name string) []error {
	var errs []error
	if len(j.Except) > 0 && len(j.Commands) == 0 {
		errs = append(errs, fmt.Errorf("jobs.%s: except leaves out of commands, and the job has none", name))
	}
	if j.Cores < 0 {
		errs = append(errs, fmt.Errorf("jobs.%s: cores is %d, and a run uses 1 core or more (unset leaves it free)", name, j.Cores))
	}
	if _, err := ParseSize(j.Memory); j.Memory != "" && err != nil {
		errs = append(errs, fmt.Errorf("jobs.%s.memory %q is not a size like 5G", name, j.Memory))
	}
	errs = append(errs, envErrors(name, j.Env)...)
	if j.QuickPackages < 0 {
		errs = append(errs, fmt.Errorf("jobs.%s: quick_packages is %d, and it counts packages (unset or 0 leaves every run in the queue)", name, j.QuickPackages))
	}
	if v := j.StallAfter; v != "" {
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("jobs.%s.stall_after %q is not a time like 30m", name, v))
		}
	}
	errs = append(errs, checkProves(name, j.Proves)...)
	errs = append(errs, checkSlotRules(name, j)...)
	for key, rules := range map[string][]string{"commands": j.Commands, "except": j.Except} {
		for _, r := range rules {
			if err := bashRule(r); err != nil {
				errs = append(errs, fmt.Errorf("jobs.%s.%s: %w", name, key, err))
			}
		}
	}
	for _, e := range j.Examples {
		if strings.TrimSpace(e) == "" || strings.ContainsAny(e, "\n\r") {
			errs = append(errs, fmt.Errorf("jobs.%s.examples: %q is not one command line", name, e))
		}
	}
	return errs
}

// checkPools is what is wrong with [pools]: a slot count under 1, and a pool
// that names no job, a job machine.toml does not have, a job another pool
// holds, a job that sets slots of its own, or is named as another job is. in
// is the pool of each job one names.
func (c Machine) checkPools() (errs []error, in map[string]string) {
	in = map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(c.Pools)) {
		p := c.Pools[name]
		if p.Slots < 1 {
			errs = append(errs, fmt.Errorf("pools.%s: slots is %d, and at least 1 has to run", name, p.Slots))
		}
		if len(p.Jobs) == 0 {
			errs = append(errs, fmt.Errorf("pools.%s: jobs names no job to share its slots", name))
		}
		if _, ok := c.Jobs[name]; ok && !slices.Contains(p.Jobs, name) {
			errs = append(errs, fmt.Errorf("pools.%s: jobs.%s has the same name and is not in the pool, so the two would share one queue", name, name))
		}
		for _, j := range p.Jobs {
			job, ok := c.Jobs[j]
			switch {
			case !ok:
				errs = append(errs, fmt.Errorf("pools.%s: machine.toml has no [jobs.%s]", name, j))
			case in[j] != "":
				errs = append(errs, fmt.Errorf("pools.%s: jobs.%s is already in pools.%s", name, j, in[j]))
			case job.Slots != 0:
				errs = append(errs, fmt.Errorf("jobs.%s: slots is set, and pools.%s holds its slots; delete it", j, name))
			}
			in[j] = name
		}
	}
	return errs, in
}

// JobCoreReserve is how many of the machine's cores the jobs' runs leave
// to everything else: the Engine, the hooks and the people at the machine.
const JobCoreReserve = 2

// JobCores is the cores the jobs' slots may all use at once: each queue's
// slots times the most cores a job in it names (a pool's jobs share its
// slots, so the largest run is the one it must hold room for).
func (c Machine) JobCores() int {
	per := map[string]int{}
	slots := map[string]int{}
	for name, j := range c.Jobs {
		q := j.Queue(name)
		slots[q] = j.Slots
		per[q] = max(per[q], j.Cores)
	}
	n := 0
	for q, cores := range per {
		n += slots[q] * cores
	}
	return n
}

// CoreErrors is what is wrong with the jobs' cores on a machine of cpus
// cores: slots x cores past the cores less JobCoreReserve, where every
// slot would run at once (the load that made the Engine's hooks miss
// their answer). Jobs with no cores count nothing.
func (c Machine) CoreErrors(cpus int) []error {
	limit := cpus - JobCoreReserve
	if n := c.JobCores(); n > limit {
		return []error{fmt.Errorf("[jobs] cores: slots x cores come to %d, past this machine's %d cores less a reserve of %d (%d): lower a job's cores or its slots", n, cpus, JobCoreReserve, limit)}
	}
	return nil
}

// bashRule is what is wrong with r as a [jobs] commands or except entry:
// the runtime's Bash(...) permission-rule form is the only one the match
// reads (jobs.Rule), so anything else matches nothing, and the slot it was
// meant to hold stays free (G-537). It names the rule r likely meant.
func bashRule(r string) error {
	inner, ok := strings.CutPrefix(r, "Bash(")
	if ok && strings.HasSuffix(inner, ")") {
		if strings.TrimSpace(strings.TrimSuffix(inner, ")")) == "" {
			return fmt.Errorf("%q holds no command, so it matches nothing", r)
		}
		return nil
	}
	meant := strings.TrimSpace(r)
	if len(meant) >= len("Bash(") && strings.EqualFold(meant[:len("Bash(")], "Bash(") {
		meant = meant[len("Bash("):]
	}
	meant = "Bash(" + strings.TrimSuffix(meant, ")") + ")"
	return fmt.Errorf("%q is not a Bash(...) rule, so it matches nothing. Did you mean %q?", r, meant)
}

// pool hands each job a pool names the pool's name and slots.
func (c *Machine) pool() {
	for name, p := range c.Pools {
		for _, j := range p.Jobs {
			job := c.Jobs[j]
			job.Pool, job.Slots = name, p.Slots
			c.Jobs[j] = job
		}
	}
}
