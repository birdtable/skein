package jobs

// What each [jobs] rule catches among the scripts the agents' repos
// declare, as check lists it (G-537): a glob that catches more than its
// author meant takes a heavy slot for a light run, and nothing else shows
// it. The scripts are read from each repo's default branch, never a
// working tree, through a reader the caller hands in.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// A Script is one script a repo declares, as the line that runs it:
// "npm run gates:fast" for a package.json script, "make race" for a
// Makefile target.
type Script struct {
	Repo, Line string
}

// A Repo is one repo whose scripts are read, and its main clone.
type Repo struct {
	Name, Clone string
}

// Show is a file of a clone at the ref the listing reads, with an error
// that is fs.ErrNotExist where the ref holds no such file.
type Show func(ctx context.Context, clone, file string) ([]byte, error)

// Catching is what check says of js: for each job with commands, the
// scripts it catches among those the repos of clones declare, read
// through git at each main clone's default branch (nil reads none), and the warnings, a repo whose scripts could not be read
// among them (Caught.Lines). Each repo is read once, whatever its agents,
// and none where no job has commands.
func Catching(ctx context.Context, git kspec.Git, js map[string]machine.Job, clones func(func(agent, repo, main, hooks string) bool)) (said, warn []string) {
	if !slices.ContainsFunc(slices.Collect(maps.Values(js)), func(j machine.Job) bool { return len(j.Commands) > 0 }) {
		return nil, nil
	}
	var repos []Repo
	seen := map[string]bool{}
	clones(func(_, repo, main, _ string) bool {
		if !seen[repo] {
			seen[repo] = true
			repos = append(repos, Repo{Name: repo, Clone: main})
		}
		return true
	})
	if len(repos) == 0 {
		return nil, nil
	}
	var show Show
	if git != nil {
		show = git.Show
	}
	scripts, unread := ReadScripts(ctx, show, repos)
	said, warn = Catches(js, scripts).Lines()
	for _, u := range unread {
		warn = append(warn, fmt.Sprintf("jobs: %s's scripts can't be read at its default branch (%v), so they are not listed; the jobs still hold by their globs", u.Repo, u.Err))
	}
	return said, warn
}

// errNoReader is a build that wires no reader of a repo's files.
var errNoReader = errors.New("this build wires no git reader")

// An Unread is a repo whose scripts could not be read, and why, naming
// the file.
type Unread struct {
	Repo string
	Err  error
}

// ReadScripts is every script repos declare in their package.json and
// Makefile, as show reads them, and each repo whose scripts could not be
// read: a job still holds by its globs whatever this reads (R9). A repo
// that holds neither file declares nothing; a nil show reads none.
func ReadScripts(ctx context.Context, show Show, repos []Repo) ([]Script, []Unread) {
	var out []Script
	var unread []Unread
	for _, r := range repos {
		if show == nil {
			unread = append(unread, Unread{Repo: r.Name, Err: errNoReader})
			continue
		}
		lines, err := declared(ctx, show, r.Clone)
		if err != nil {
			unread = append(unread, Unread{Repo: r.Name, Err: err})
			continue
		}
		for _, l := range lines {
			out = append(out, Script{Repo: r.Name, Line: l})
		}
	}
	return out, unread
}

// declared is the lines that run clone's package.json scripts and
// Makefile targets, or what could not be read, naming the file.
func declared(ctx context.Context, show Show, clone string) ([]string, error) {
	var lines []string
	pkg, err := show(ctx, clone, "package.json")
	switch {
	case err == nil:
		names, err := PackageScripts(pkg)
		if err != nil {
			return nil, inFile("package.json", err)
		}
		for _, n := range names {
			lines = append(lines, "npm run "+n)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, inFile("package.json", err)
	}
	mk, err := show(ctx, clone, "Makefile")
	switch {
	case err == nil:
		for _, t := range MakeTargets(mk) {
			lines = append(lines, "make "+t)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, inFile("Makefile", err)
	}
	return lines, nil
}

// inFile is err, read from file, naming it first.
func inFile(file string, err error) error { return fmt.Errorf("%s: %w", file, err) }

// PackageScripts are the names of a package.json's scripts, sorted.
func PackageScripts(b []byte) ([]string, error) {
	var p struct {
		Scripts map[string]json.RawMessage `json:"scripts"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("not JSON a package.json holds: %w", err)
	}
	var names []string
	for n := range p.Scripts {
		if strings.TrimSpace(n) != "" && !strings.ContainsAny(n, "\n\r") {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names, nil
}

// MakeTargets are the targets a Makefile names a person runs, sorted:
// each word before a rule's colon, leaving out recipes, assignments
// (=, :=, ::=), define blocks, continued lines, pattern and variable
// targets, special ones (.PHONY) and file paths.
func MakeTargets(b []byte) []string {
	seen := map[string]bool{}
	cont, define := false, false
	for line := range strings.SplitSeq(string(b), "\n") {
		line = strings.TrimSuffix(line, "\r")
		was := cont
		cont = strings.HasSuffix(line, "\\")
		word := strings.TrimSpace(line)
		switch {
		case define:
			define = word != "endef"
			continue
		case strings.HasPrefix(word, "define ") || word == "define":
			define = true
			continue
		case was || line == "" || line[0] == '\t' || line[0] == ' ' || line[0] == '#':
			continue
		}
		i := strings.IndexByte(line, ':')
		if i <= 0 || strings.HasPrefix(line[i:], ":=") || strings.HasPrefix(line[i:], "::=") {
			continue
		}
		head := line[:i]
		if strings.ContainsAny(head, "=$%?+!") {
			continue
		}
		for t := range strings.FieldsSeq(head) {
			if !strings.HasPrefix(t, ".") && !strings.Contains(t, "/") {
				seen[t] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// Caught is what jobs' rules catch among the declared scripts.
type Caught struct {
	// ByJob is each job's scripts: one of its commands catches each, and
	// none of its except. A job with no commands is not here.
	ByJob map[string][]Script
	// Wide is each rule that catches more than one script of a repo.
	Wide []Wide
	// Overlaps are the scripts two jobs or more catch, each with the job
	// that takes it.
	Overlaps []Overlap
	// Loose are the scripts that look like a gate, that no job catches and
	// no except leaves out on purpose.
	Loose []Script
}

// A Wide is one rule of a job and the scripts of one repo it catches.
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

// Catches is what each job's rules catch among scripts, matched as the
// hook matches a command (Rule, then except), the script's line taken as
// one simple command.
func Catches(jobs map[string]machine.Job, scripts []Script) Caught {
	names := slices.Sorted(maps.Keys(jobs))
	c := Caught{ByJob: map[string][]Script{}}
	wide := map[[3]string][]Script{}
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
	for _, k := range slices.SortedFunc(maps.Keys(wide), func(a, b [3]string) int {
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
// in wide, by job, rule and repo.
func caughtBy(jobs map[string]machine.Job, names []string, s Script, wide map[[3]string][]Script) (by []string, freed bool) {
	words := strings.Fields(s.Line)
	for _, n := range names {
		j := jobs[n]
		if excepted(j, words) {
			freed = true
			continue
		}
		hit := false
		for _, r := range j.Commands {
			if Rule(r, words) {
				k := [3]string{n, r, s.Repo}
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
func oneQueue(jobs map[string]machine.Job, by []string) bool {
	q := jobs[by[0]].Queue(by[0])
	for _, n := range by[1:] {
		if jobs[n].Queue(n) != q {
			return false
		}
	}
	return true
}

// gateLike is whether a script's line names a gate by one of gateWords.
func gateLike(line string) bool {
	name := line[strings.LastIndexByte(line, ' ')+1:]
	for _, w := range gateWords {
		if strings.Contains(strings.ToLower(name), w) {
			return true
		}
	}
	return false
}

// Lines are what check says of c: a line a job, naming each repo's
// scripts it catches, and the warnings, a wide rule, an overlap and a
// gate no job catches each. Each is said, never refused.
func (c Caught) Lines() (said, warn []string) {
	for _, n := range slices.Sorted(maps.Keys(c.ByJob)) {
		said = append(said, n+" catches "+byRepo(c.ByJob[n]))
	}
	for _, w := range c.Wide {
		warn = append(warn, fmt.Sprintf("jobs.%s: %s catches %d scripts of %s: %s; an except leaves out one it should not hold", w.Job, w.Rule, len(w.Scripts), w.Scripts[0].Repo, lines(w.Scripts)))
	}
	for _, o := range c.Overlaps {
		warn = append(warn, fmt.Sprintf("%s's %s is caught by jobs %s; a run of it waits for %s", o.Repo, o.Line, strings.Join(o.Jobs, " and "), o.Takes))
	}
	for _, s := range c.Loose {
		warn = append(warn, fmt.Sprintf("%s's %s looks like a gate, and no job catches it", s.Repo, s.Line))
	}
	return said, warn
}

// byRepo is scripts as one phrase, repo by repo, in the order given.
func byRepo(scripts []Script) string {
	if len(scripts) == 0 {
		return "none of the scripts read"
	}
	var parts []string
	for i := 0; i < len(scripts); {
		j := i
		for j < len(scripts) && scripts[j].Repo == scripts[i].Repo {
			j++
		}
		parts = append(parts, scripts[i].Repo+": "+lines(scripts[i:j]))
		i = j
	}
	return strings.Join(parts, "; ")
}

// lines are the scripts' lines, joined by commas.
func lines(scripts []Script) string {
	out := make([]string, len(scripts))
	for i, s := range scripts {
		out[i] = s.Line
	}
	return strings.Join(out, ", ")
}
