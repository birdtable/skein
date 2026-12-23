package jobs

// What each [jobs] rule catches among the lines machine.toml names as its
// jobs' examples, as check and doctor list it (G-537): a glob that catches
// more than its author meant takes a heavy slot for a light run, and
// nothing else shows it. The lines are configuration's own: skein reads no
// tool's file (a package.json, a Makefile) to find them.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A Script is one example line a job names, as a person types it:
// "npm run gates:fast", "make race".
type Script struct {
	Job, Line string
}

// Catching is what check and doctor say of js: for each job with
// commands, the example lines its commands catch among every job's
// examples, and the warnings. Nothing is said where no job has commands or
// no job names an example.
func Catching(js map[string]roster.Job) (said, warn []string) {
	if !slices.ContainsFunc(slices.Collect(maps.Values(js)), func(j roster.Job) bool { return len(j.Commands) > 0 }) {
		return nil, nil
	}
	ex := Examples(js)
	if len(ex) == 0 {
		return nil, nil
	}
	return Catches(js, ex).Lines()
}

// Examples are every job's example lines, job by job in name order, each
// line once: the first job that names it.
func Examples(js map[string]roster.Job) []Script {
	var out []Script
	seen := map[string]bool{}
	for _, n := range slices.Sorted(maps.Keys(js)) {
		for _, l := range js[n].Examples {
			if l = strings.TrimSpace(l); l != "" && !seen[l] {
				seen[l] = true
				out = append(out, Script{Job: n, Line: l})
			}
		}
	}
	return out
}

// Caught is what jobs' rules catch among the example lines.
type Caught struct {
	// ByJob is each job's scripts: one of its commands catches each, and
	// none of its except. A job with no commands is not here.
	ByJob map[string][]Script
	// Wide is each rule that catches more than one example.
	Wide []Wide
	// Overlaps are the scripts two jobs or more catch, each with the job
	// that takes it.
	Overlaps []Overlap
	// Loose are the scripts that look like a gate, that no job catches and
	// no except leaves out on purpose.
	Loose []Script
}

// A Wide is one rule of a job and the examples it catches.
type Wide struct {
	Job, Rule string
	Scripts   []Script
}

// An Overlap is a script and the jobs that catch it, by name, and the one
// a run of it takes: the one with the fewest slots, then the first by name.
type Overlap struct {
	Script
	Jobs  []string
	Takes string
}

// gateWords are words a script's name holds when it is likely a gate, a
// run a slot was meant to hold (#412's half, folded into G-537). A plain
// test run is not one: the operator left those out of every slot (2 Dec).
var gateWords = strings.Fields("gate check verify race e2e journey integration release") //nolint:gochecknoglobals // a fixed list, read only

// Catches is what each job's rules catch among scripts, the example lines,
// matched as the hook matches a command (Rule, then except), each line
// taken as one simple command.
func Catches(jobs map[string]roster.Job, scripts []Script) Caught {
	names := slices.Sorted(maps.Keys(jobs))
	c := Caught{ByJob: map[string][]Script{}}
	wide := map[[2]string][]Script{}
	for _, n := range names {
		if len(jobs[n].Commands) > 0 {
			c.ByJob[n] = nil
		}
	}
	for _, s := range scripts {
		words := strings.Fields(s.Line)
		by, freed := caughtBy(jobs, names, s, wide)
		for _, n := range by {
			c.ByJob[n] = append(c.ByJob[n], s)
		}
		switch takes, _ := fewest(jobs, names, words); {
		case len(by) == 0 && !freed && gateLike(s.Line):
			c.Loose = append(c.Loose, s)
		case len(by) > 1 && !oneQueue(jobs, by):
			c.Overlaps = append(c.Overlaps, Overlap{Script: s, Jobs: by, Takes: takes})
		}
	}
	for _, k := range slices.SortedFunc(maps.Keys(wide), func(a, b [2]string) int {
		return strings.Compare(strings.Join(a[:], "\x00"), strings.Join(b[:], "\x00"))
	}) {
		if len(wide[k]) > 1 {
			c.Wide = append(c.Wide, Wide{Job: k[0], Rule: k[1], Scripts: wide[k]})
		}
	}
	return c
}

// caughtBy is the jobs of names one of whose commands catches s, and
// whether an except of any job leaves it out; each rule's catch is noted
// in wide, by job and rule.
func caughtBy(jobs map[string]roster.Job, names []string, s Script, wide map[[2]string][]Script) (by []string, freed bool) {
	words := strings.Fields(s.Line)
	for _, n := range names {
		j := jobs[n]
		if excepted(j, words) {
			freed = true
			continue
		}
		hit := false
		for _, r := range j.Commands {
			if Holds(r, words) {
				k := [2]string{n, r}
				wide[k] = append(wide[k], s)
				hit = true
			}
		}
		if hit {
			by = append(by, n)
		}
	}
	return by, freed
}

// oneQueue is whether every job of by waits in one queue, a pool's: a run
// takes a slot of the same pool whichever of them it is matched to.
func oneQueue(jobs map[string]roster.Job, by []string) bool {
	q := jobs[by[0]].Queue(by[0])
	for _, n := range by[1:] {
		if jobs[n].Queue(n) != q {
			return false
		}
	}
	return true
}

// gateLike is whether an example's line names a gate by one of gateWords.
func gateLike(line string) bool {
	name := line[strings.LastIndexByte(line, ' ')+1:]
	for _, w := range gateWords {
		if strings.Contains(strings.ToLower(name), w) {
			return true
		}
	}
	return false
}

// Lines are what check says of c: a line a job, naming the examples it
// catches, and the warnings, a wide rule, an overlap and a gate no job
// catches each. Each is said, never refused.
func (c Caught) Lines() (said, warn []string) {
	for _, n := range slices.Sorted(maps.Keys(c.ByJob)) {
		said = append(said, n+" catches "+caught(c.ByJob[n]))
	}
	for _, w := range c.Wide {
		warn = append(warn, fmt.Sprintf("jobs.%s: %s catches %d examples: %s; an except leaves out one it should not hold", w.Job, w.Rule, len(w.Scripts), lines(w.Scripts)))
	}
	for _, o := range c.Overlaps {
		warn = append(warn, fmt.Sprintf("%s is caught by jobs %s; a run of it waits for %s", o.Line, strings.Join(o.Jobs, " and "), o.Takes))
	}
	for _, s := range c.Loose {
		warn = append(warn, fmt.Sprintf("%s looks like a gate, and no job catches it", s.Line))
	}
	return said, warn
}

// caught is the examples a job catches as one phrase, in the order given.
func caught(scripts []Script) string {
	if len(scripts) == 0 {
		return "none of the examples"
	}
	return lines(scripts)
}

// lines are the examples' lines, joined by commas.
func lines(scripts []Script) string {
	out := make([]string, len(scripts))
	for i, s := range scripts {
		out[i] = s.Line
	}
	return strings.Join(out, ", ")
}
