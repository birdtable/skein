// Package runlog reads a project's run logs:
// the Markdown files under [runs] dir on the default branch of
// [runs] repo, or a team's own runs, where each agent writes its `NOW (<name>):` line and the E2E
// role its verdicts. It reads the remote's branch, so a line
// left on a local branch is not read, and the agent is told so.
package runlog

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Source lists and reads the run logs. It is spec.RunSource, so that a layer
// above the facts can name it without importing this package.
type Source = spec.RunSource

// ErrNoRemote is a Git built with no Remote to read through: SourceWith
// builds one with it.
var ErrNoRemote = errors.New("the run logs' Git has no Remote to read the default branch through")

// Git is the run logs on the default branch of a main clone, read through
// Remote.
type Git struct {
	Clone, Repo, Dir string
	Remote           spec.Git
}

// FetchEvery is how often a clone's run logs are fetched: agents booting
// together, and the view, share one fetch a minute.
const FetchEvery = spec.RunLogFetchEvery

// Stale is returned with the files when the clone's fetch failed and the
// last fetched ref was read instead. A stale run log can't grant work, as
// a stale phase can, so the reader goes on with it and says so.
type Stale struct {
	Err  error
	Last time.Time
}

func (s *Stale) Error() string {
	when := "its last fetch, at a time not known"
	if !s.Last.IsZero() {
		when = s.Last.UTC().Format("2006-01-02 15:04Z")
	}
	return fmt.Sprintf("run log as of %s; the fetch just failed: %v", when, s.Err)
}

func (s *Stale) Unwrap() error { return s.Err }

// StaleOf is the *Stale in err, if it is one.
func StaleOf(err error) (*Stale, bool) {
	var s *Stale
	return s, errors.As(err, &s)
}

// Files are the Markdown files under Dir, after the clone's remote refs are
// fetched, at most once in FetchEvery: nothing else fetches a clone only the
// run logs read. A failed fetch reads the last fetched ref and returns a
// *Stale beside the files; a clone with no ref at all is an error.
func (g Git) Files(ctx context.Context) ([]string, error) {
	if g.Remote == nil {
		return nil, ErrNoRemote
	}
	last, ferr := g.Remote.FetchIfOld(ctx, g.Clone, FetchEvery, time.Now())
	all, err := g.Remote.Files(ctx, g.Clone, g.Dir)
	if err != nil {
		if ferr != nil {
			err = fmt.Errorf("%w (and the fetch failed: %w)", err, ferr)
		}
		return nil, err
	}
	var md []string
	for _, f := range all {
		if strings.HasSuffix(f, ".md") {
			md = append(md, f)
		}
	}
	if ferr != nil {
		return md, &Stale{Err: ferr, Last: last}
	}
	return md, nil
}

// Read is one file on the default branch.
func (g Git) Read(ctx context.Context, file string) ([]byte, error) {
	if g.Remote == nil {
		return nil, ErrNoRemote
	}
	return g.Remote.Show(ctx, g.Clone, file)
}

// Where is the repo and its default branch.
func (g Git) Where() string { return g.Repo + " on its default branch" }

// SourceWith opens the run logs at r, one of f's: the project's [runs] or
// a team's (formation.RunsFor, RunLogs), read through remote from the clone
// d places.
func SourceWith(d paths.Dirs, remote spec.Git) func(f *formation.Formation, r formation.Runs) (Source, error) {
	return func(f *formation.Formation, r formation.Runs) (Source, error) {
		clone, err := f.CloneDir(d, r.Repo)
		if err != nil {
			return nil, err
		}
		return Git{Clone: clone, Repo: r.Repo, Dir: r.Folder(), Remote: remote}, nil
	}
}

// Fake is run logs a test holds, by path.
type Fake struct {
	Logs map[string]string
	Err  error
	// Repo is the repo Where names, "" for acme/hq.
	Repo string
	// At is when Blame says each line was written, and Times a line's own
	// time by its text.
	At    time.Time
	Times map[string]time.Time
}

// Files are the fake's paths, sorted.
func (f Fake) Files(context.Context) ([]string, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	out := make([]string, 0, len(f.Logs))
	for k := range f.Logs {
		out = append(out, k)
	}
	slices.Sort(out)
	return out, nil
}

// Read is one fake log.
func (f Fake) Read(_ context.Context, file string) ([]byte, error) {
	s, ok := f.Logs[file]
	if !ok {
		return nil, errors.New("no such log")
	}
	return []byte(s), nil
}

// Where is the fake's repo.
func (f Fake) Where() string { return cmp.Or(f.Repo, "acme/hq") + " on its default branch" }

// Newest is the team's newest log: the last by name under dir/<team>/ when
// there is one, else under dir itself. Run logs are named by date, so the
// last by name is the newest.
func Newest(files []string, dir, team string) string {
	pick := func(prefix string, direct bool) string {
		best := ""
		for _, f := range files {
			if !strings.HasPrefix(f, prefix) {
				continue
			}
			if direct && strings.Contains(strings.TrimPrefix(f, prefix), "/") {
				continue
			}
			if base := path.Base(f); best == "" || base > path.Base(best) {
				best = f
			}
		}
		return best
	}
	dir = strings.Trim(dir, "/")
	if dir != "" {
		dir += "/"
	}
	if team != "" {
		if f := pick(dir+team+"/", true); f != "" {
			return f
		}
	}
	return pick(dir, true)
}

// A Line is one line of a log, and where it is.
type Line struct {
	Text string
	File string
	N    int
}

// Where is file:line.
func (l Line) Where() string { return fmt.Sprintf("%s:%d", l.File, l.N) }

// nowNamed is a NOW line naming its agent: `NOW (builder-2): ...`, with
// list marks, emphasis or a time before it.
var nowNamed = regexp.MustCompile(`(?:^|[\s*_>-])NOW \(([a-z][a-z0-9-]{0,39})\):\s*(.+)$`)

// nowBare is a bare `NOW: ...`.
var nowBare = regexp.MustCompile(`(?:^|[\s*_>-])NOW:\s*(.+)$`)

// heading is a Markdown heading.
var heading = regexp.MustCompile(`^#{1,6}\s+(.*)$`)

// Now is agent's newest NOW line across files, newest file first and the
// last line in a file: a `NOW (<agent>):` line, else a bare `NOW:` under a
// heading that names the agent. A line marked process: is never one.
func Now(ctx context.Context, src Source, files []string, agent string) (Line, bool, error) {
	ordered := slices.Clone(files)
	slices.SortFunc(ordered, func(a, b string) int { return strings.Compare(path.Base(b), path.Base(a)) })
	var bare *Line
	for _, f := range ordered {
		b, err := src.Read(ctx, f)
		if err != nil {
			return Line{}, false, fmt.Errorf("%s: %w", f, err)
		}
		named, own := scanNow(string(b), f, agent)
		if named != nil {
			return *named, true, nil
		}
		if own != nil && bare == nil {
			bare = own
		}
	}
	if bare != nil {
		return *bare, true, nil
	}
	return Line{}, false, nil
}

func scanNow(text, file, agent string) (named, own *Line) {
	under := false
	for i, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if m := heading.FindStringSubmatch(t); m != nil {
			under = namesAgent(m[1], agent)
			continue
		}
		if strings.Contains(strings.ToLower(t), "process:") {
			continue
		}
		if m := nowNamed.FindStringSubmatch(t); m != nil {
			if m[1] == agent {
				named = &Line{Text: "NOW (" + agent + "): " + strings.TrimSpace(m[2]), File: file, N: i + 1}
			}
			continue
		}
		if m := nowBare.FindStringSubmatch(t); m != nil && under {
			own = &Line{Text: "NOW: " + strings.TrimSpace(m[1]), File: file, N: i + 1}
		}
	}
	return named, own
}

// namesAgent is whether a heading names agent as a word.
func namesAgent(h, agent string) bool {
	for _, w := range strings.FieldsFunc(h, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	}) {
		if w == agent {
			return true
		}
	}
	return false
}

// ReadAll are the run logs from the day before since on, from every place
// f names (formation.RunLogs), by path: a team's own logs by repo:path, so
// two repos' same-named files stay two. Each place that can't be
// read is one line of why, and the rest are still read.
func ReadAll(ctx context.Context, f *formation.Formation, since time.Time, open func(*formation.Formation, formation.Runs) (Source, error)) (map[string]string, []string) {
	places := f.RunLogs()
	if len(places) == 0 {
		return nil, []string{f.Name() + " has no [runs] and no team has runs"}
	}
	cutoff := since.UTC().AddDate(0, 0, -1).Format("2006-01-02")
	out := map[string]string{}
	var errs []string
	for _, p := range places {
		key := func(file string) string { return file }
		if !p.Project {
			key = func(file string) string { return p.Repo + ":" + file }
		}
		src, err := open(f, p.Runs)
		if err != nil {
			errs = append(errs, p.Repo+": "+err.Error())
			continue
		}
		files, err := src.Files(ctx)
		if st, ok := StaleOf(err); ok {
			errs = append(errs, p.Repo+": "+st.Error())
			err = nil
		}
		if err != nil {
			errs = append(errs, p.Repo+": "+err.Error())
			continue
		}
		for _, file := range files {
			if d := dated.FindString(file); d != "" && d < cutoff {
				continue
			}
			b, err := src.Read(ctx, file)
			if err != nil {
				errs = append(errs, key(file)+": "+err.Error())
				continue
			}
			out[key(file)] = string(b)
		}
	}
	return out, errs
}

var dated = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// Proofs reads the run logs since once and returns what asks whether a tree
// has a verdict that proved it (ProvenTree). The run log is shared, so only an
// agent the roster makes an e2e is believed. errs are the places that
// could not be read.
func Proofs(ctx context.Context, f *formation.Formation, since time.Time, open func(*formation.Formation, formation.Runs) (Source, error)) (proof func(tree string) (Verdict, bool), errs []string) {
	vs, errs := e2eVerdicts(ctx, f, since, open)
	return func(tree string) (Verdict, bool) { return ProvenTree(vs, tree) }, errs
}

// e2eVerdicts are the verdicts of the run logs since that an e2e agent wrote, in file order.
func e2eVerdicts(ctx context.Context, f *formation.Formation, since time.Time, open func(*formation.Formation, formation.Runs) (Source, error)) (vs []Verdict, errs []string) {
	logs, errs := ReadAll(ctx, f, since, open)
	files := make([]string, 0, len(logs))
	for file := range logs {
		files = append(files, file)
	}
	slices.Sort(files)
	for _, file := range files {
		// a rejected verdict-shaped line is not an unread log: errs makes
		// the gate hold every landing, a proven one too, so one typo in a
		// run log would stop them all. The morning report names it.
		read, _ := Verdicts(logs[file], file)
		for _, v := range read {
			if isE2E(f, v.Agent) {
				vs = append(vs, v)
			}
		}
	}
	return vs, errs
}

// noProofWords says what an unproven tree lacks: the train's line once the logs hold one, since
// the first train line ends the old forms (ProvenTree), and "make verify" before it.
func noProofWords(vs []Verdict) string {
	for _, v := range vs {
		if trainShaped(v.Note) {
			return "no E2E train line names it with every tier (tree <hash>: train on= start= end= go= ... bin=)"
		}
	}
	return "no E2E verdict names it with make verify or task verify"
}

// ProofOf is the verdict that proved tree in the run logs since, and false
// when none did, with refused saying why. commitTree reads a commit's tree in
// the clone the tree is pushed from: a proof whose commit is not the tree its
// note names proves nothing; one whose commit could not be read is among
// errs.
func ProofOf(ctx context.Context, f *formation.Formation, tree string, since time.Time, open func(*formation.Formation, formation.Runs) (Source, error), commitTree func(ctx context.Context, sha string) (string, error)) (v Verdict, ok bool, refused string, errs []string) {
	vs, errs := e2eVerdicts(ctx, f, since, open)
	if v, ok = ProvenTree(vs, tree); !ok {
		return v, false, noProofWords(vs), errs
	}
	if v.SHA == "" {
		return v, false, v.Where + " names no commit, so the tree it ran on cannot be checked", errs
	}
	got, err := commitTree(ctx, v.SHA)
	if err != nil {
		return v, false, "its commit could not be read", append(errs, v.Where+": commit "+v.SHA+": "+err.Error())
	}
	if line := ProvedHash(v, tree); !strings.HasPrefix(got, line) {
		return v, false, fmt.Sprintf("%s names commit %s, whose tree is %s, not tree %s", v.Where, v.SHA, got, line), errs
	}
	return v, true, "", errs
}

// isE2E is whether the roster's agent name is of kind e2e.
func isE2E(f *formation.Formation, name string) bool {
	a, ok := f.Agent(name)
	return ok && a.Role == "e2e"
}

// ReadingOf is f's, for the logs in repo.
func ReadingOf(f *formation.Formation, repo string) Reading {
	r := Reading{Project: f.Project, Repo: repo, Agents: map[string]string{}, Repos: map[string]string{}, Rules: Rules(verdictsOf(f))}
	name := func(full string) {
		if _, n, ok := strings.Cut(full, "/"); ok {
			r.Repos[n] = full
		}
	}
	name(repo)
	for _, a := range f.Agents {
		if a.Repo != "" {
			r.Agents[a.Name] = a.Repo
			name(a.Repo)
		}
	}
	return r
}

// verdictsOf are f's verdict rules, or DefaultVerdicts when it sets none.
func verdictsOf(f *formation.Formation) []VerdictRule {
	rs, set := f.VerdictRules()
	if !set {
		return DefaultVerdicts
	}
	out := make([]VerdictRule, 0, len(rs))
	for _, r := range rs {
		out = append(out, VerdictRule(r))
	}
	return out
}
