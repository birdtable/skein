package watch

// A CI run that ends on a fleet pull request's head is told to the agent
// that pushed it and to that agent's lead, once a run (#4209): no agent may
// sleep or poll, so without it the run's end waits for the idle alarm.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/waits"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// CIEnded is a CI run on an open pull request's head commit that has ended.
const CIEnded = "CI run ended"

// CIWindow is how long after a run ends it is still told, and how long the
// marks of one told are kept: an older run is never told, so a round that
// reads no forge, or cannot, never tells one again.
const CIWindow = 2 * time.Hour

// CheckedOut is the branch a roster agent's folder has out, "" when it has
// none or could not be read.
type CheckedOut func(ctx context.Context, a formation.Agent) string

// CI is the findings for the CI runs that ended within CIWindow of now on
// the head commit of an open pull request of a repo the roster names,
// pushed by a roster agent (pushers.of): one a run, told to the agent and to
// its lead. A run on a commit the pull request no longer has at its head is
// none. unread names each repo whose pull requests could not be read, and
// why; nothing is found for it (R9: it fails open).
func CI(ctx context.Context, forge spec.Forge, f *formation.Formation, out CheckedOut, now time.Time) (found []Finding, unread []string) {
	who := pushers{f: f, out: out}
	for _, repo := range rosterRepos(f) {
		pulls, err := forge.Pulls(ctx, repo)
		if err != nil {
			unread = append(unread, repo+": "+err.Error())
			continue
		}
		for _, p := range pulls {
			a, ok := who.of(ctx, p)
			if !ok {
				continue
			}
			for _, r := range p.Runs {
				if !r.Done() || r.SHA != p.HeadSHA || r.Ended.IsZero() || now.Sub(r.Ended) >= CIWindow {
					continue
				}
				found = append(found, ciFinding(a, p, r))
			}
		}
	}
	return found, unread
}

// rosterRepos are the repos the roster names, owner/name, each once and in
// order: its agents' repos and its [repos] tables.
func rosterRepos(f *formation.Formation) []string {
	var out []string
	for _, a := range f.Agents {
		if formation.IsRepo(a.Repo) {
			out = append(out, a.Repo)
		}
	}
	for r := range f.Repos {
		if formation.IsRepo(r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// pushers says which roster agent pushed a pull request, reading each
// agent's folder at most once.
type pushers struct {
	f    *formation.Formation
	out  CheckedOut
	read map[string]string
}

// of is the roster agent that pushed p: the one its head commit's
// Skein-Agent trailer names; else the one whose branch p's is, its own or one
// named from it (skein/builder-2-4209), the longest such where two agents'
// names share a start; else the one agent of p's repo whose folder has p's
// branch out, which misses an agent that moved its folder off the branch
// after the push. A trailer naming no roster agent falls through, and two
// agents with the branch out are none: a note to the wrong one wakes it for
// nothing.
func (w *pushers) of(ctx context.Context, p spec.Pull) (formation.Agent, bool) {
	if name := trailerAgent(p.HeadMessage); name != "" {
		if a, ok := w.f.Agent(name); ok {
			return a, true
		}
	}
	var got formation.Agent
	best := 0
	for _, a := range w.f.Agents {
		own := a.Branch()
		if (p.Branch == own || strings.HasPrefix(p.Branch, own+"-") || strings.HasPrefix(p.Branch, own+"/")) && len(own) > best {
			got, best = a, len(own)
		}
	}
	if best > 0 || w.out == nil || p.Branch == "" {
		return got, best > 0
	}
	if w.read == nil {
		w.read = map[string]string{}
	}
	n := 0
	for _, a := range w.f.Agents {
		if a.Repo != p.Repo {
			continue
		}
		b, ok := w.read[a.Name]
		if !ok {
			b = w.out(ctx, a)
			w.read[a.Name] = b
		}
		if b == p.Branch {
			got, n = a, n+1
		}
	}
	return got, n == 1
}

// ciFinding is run r's finding on p, pushed by a: told to a, and to a's lead
// unless that is the operator.
func ciFinding(a formation.Agent, p spec.Pull, r spec.CIRun) Finding {
	lead := a.Parent()
	if lead == formation.Operator {
		lead = ""
	}
	jobs := make([]string, 0, len(r.Jobs))
	for _, j := range r.Jobs {
		jobs = append(jobs, j.Name+" "+j.State)
	}
	name := ""
	if r.Name != "" {
		name = " (" + r.Name + ")"
	}
	return Finding{Agent: a.Name, Kind: CIEnded, Since: r.Ended, Lead: lead, Senders: []string{a.Name}, Run: p.Repo + "/" + r.ID,
		Detail: fmt.Sprintf("%s#%d (%s): run %s%s on %s ended %s at %s: %s",
			p.Repo, p.Number, p.Branch, r.ID, name, short(r.SHA), r.Conclusion, r.Ended.UTC().Format("15:04Z"), strings.Join(jobs, ", "))}
}

// short is a commit's first 9 characters, as git's short form shows it.
func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}

// ciKept is whether key, a mark in the ledger, is a CI run's told within
// CIWindow of now, which Round keeps whether or not this round found it.
func ciKept(key string, now time.Time) bool {
	parts := strings.SplitN(key, "|", 4)
	if len(parts) < 4 || !isCI(parts[1]) {
		return false
	}
	at, err := time.Parse(time.RFC3339, parts[2])
	return err == nil && now.Sub(at) < CIWindow
}

// CIReads is one watch's reads of the CI runs: at most one in Every, since
// a read is a call a repo out of a budget every fleet on the machine shares
// and a round can run every few seconds, and what the last could not read.
type CIReads struct {
	Every time.Duration
	last  time.Time
	said  string
}

// Round is CI's findings when Every has passed since the last read, none
// between reads and none with no forge. line is what to say, "" for nothing:
// a warning, warn, when a read could not read a repo and the read before it
// said otherwise, and a note when a read reads again; each is said once.
func (c *CIReads) Round(ctx context.Context, forge spec.Forge, f *formation.Formation, out CheckedOut, d paths.Dirs, now time.Time) (found []Finding, line string, warn bool) {
	if forge == nil || !c.last.IsZero() && now.Sub(c.last) < c.Every {
		return nil, "", false
	}
	c.last = now
	found, unread := CI(ctx, forge, f, out, now)
	// The runs the agents wait on are read in the same call's turn, one read
	// a repo that has a wait and none where none does (#3591).
	ws, err := waits.List(d, f.Project)
	if err != nil {
		unread = append(unread, "the record of waits: "+err.Error())
	}
	answers, wunread := Waits(ctx, forge, ws, now)
	found = append(found, answers...)
	unread = append(unread, wunread...)
	say := strings.Join(unread, "; ")
	switch was := c.said; {
	case say == was:
	case say != "":
		line, warn = "the CI runs on open pull requests could not be read, so no run's end is told: "+say, true
	default:
		line = "the CI runs on open pull requests read again"
	}
	c.said = say
	return found, line, warn
}

// WiredForge is the forge the CI runs are read through: the ticket reader
// cmd/skein wires, nil where none is wired, as in a test.
func WiredForge() spec.Forge {
	if f, ok := tickets.Reader().(spec.Forge); ok {
		return f
	}
	return nil
}

// FolderBranch is the CheckedOut that reads each agent's folder through
// git's status: the branch it has out, "" where it has none (a detached
// head), the folder is not there, or git is nil or could not read it.
func FolderBranch(d paths.Dirs, f *formation.Formation, git spec.Git) CheckedOut {
	return func(ctx context.Context, a formation.Agent) string {
		if git == nil {
			return ""
		}
		dir, err := f.AgentDir(d, a)
		if err != nil {
			return ""
		}
		w, err := git.Status(ctx, dir)
		if err != nil || w.Branch == "HEAD" {
			return ""
		}
		return w.Branch
	}
}

// trailerAgent is the Skein-Agent trailer's value in a commit message, ""
// for none: domain/identity's Parse, read here since the watch's domain does
// not import identity's (testdata/pairs.tsv), and held equal to it by a test.
// A trailer is a line of the last paragraph that holds text, its key matched
// whole and in any case, the first of two kept.
func trailerAgent(message string) string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	start := end
	for start > 0 && strings.TrimSpace(lines[start-1]) != "" {
		start--
	}
	for _, line := range lines[start:end] {
		key, v, ok := strings.Cut(line, ":")
		if ok && key == strings.TrimSpace(key) && strings.EqualFold(key, "Skein-Agent") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
