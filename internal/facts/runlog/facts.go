package runlog

// The run logs' facts for the index: each version of
// an agent's NOW line, at the time the commit that wrote it landed, and
// each line a project's verdict rules match, as the ticket's outcome. A
// run log is edited in place, so it is read whole when its blob changed,
// and a line is keyed by its text: a NOW line edited is another row, and
// the one before it stays, so the rows are the line's history.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Indexed is a Source the index reads on from: its files' blob ids say
// which changed, and blame when each line was written.
type Indexed interface {
	Source
	Blobs(ctx context.Context) (map[string]string, error)
	Blame(ctx context.Context, file string) ([]spec.Blamed, error)
}

// A Store keeps what the reader read between processes: the index's
// Feeder.
type Store interface {
	Resume(ctx context.Context, id fact.FileID) (fact.Held, bool, error)
	Note(id fact.FileID, path string, from, to int64, state []byte, f fact.Facts)
}

// StateVersion is the reader's state's shape: the blob id it read. Another
// version is read again, which writes nothing twice.
const StateVersion = 1

type logState struct {
	V    int    `json:"v"`
	Blob string `json:"blob"`
}

// Blobs are the run logs' blob ids at origin/HEAD, after a fetch at most
// once in FetchEvery, as Files.
func (g Git) Blobs(ctx context.Context) (map[string]string, error) {
	if g.Remote == nil {
		return nil, ErrNoRemote
	}
	last, ferr := g.Remote.FetchIfOld(ctx, g.Clone, FetchEvery, time.Now())
	all, err := g.Remote.Blobs(ctx, g.Clone, g.Dir)
	if err != nil {
		return nil, err
	}
	for f := range all {
		if !strings.HasSuffix(f, ".md") {
			delete(all, f)
		}
	}
	if ferr != nil {
		return all, &Stale{Err: ferr, Last: last}
	}
	return all, nil
}

// Blame is one file at origin/HEAD, each line with its commit's time.
func (g Git) Blame(ctx context.Context, file string) ([]spec.Blamed, error) {
	if g.Remote == nil {
		return nil, ErrNoRemote
	}
	return g.Remote.Blame(ctx, g.Clone, file)
}

// Blobs are the fake's logs, each its text's digest.
func (f Fake) Blobs(context.Context) (map[string]string, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	out := map[string]string{}
	for k, v := range f.Logs {
		s := sha256.Sum256([]byte(v))
		out[k] = hex.EncodeToString(s[:])
	}
	return out, nil
}

// Blame is one fake log, every line at f.At, or at its own At[line text].
func (f Fake) Blame(_ context.Context, file string) ([]spec.Blamed, error) {
	s, ok := f.Logs[file]
	if !ok {
		return nil, fmt.Errorf("%s: no such log", file)
	}
	var out []spec.Blamed
	for l := range strings.SplitSeq(strings.TrimSuffix(s, "\n"), "\n") {
		at := f.At
		if t, ok := f.Times[l]; ok {
			at = t
		}
		out = append(out, spec.Blamed{Text: l, At: at})
	}
	return out, nil
}

// A Reading is what the reader needs of a project to read its run logs:
// the repo the logs are in, each agent's repo, the repos it names by
// their name alone (shop#41), and its verdict rules.
type Reading struct {
	Project, Repo string
	Agents        map[string]string // agent: owner/repo
	Repos         map[string]string // name: owner/repo
	Rules         []Rule
}

// A Rule is a compiled verdict rule.
type Rule struct {
	re                   *regexp.Regexp
	outcome              string
	ticket, sha, agentAt int
}

// A VerdictRule is a [[verdicts]] entry as the reader takes it: Match, a
// regular expression with a ticket group and, where the form has them, a
// sha group and an agent group, and the Outcome a line it matches is.
type VerdictRule struct {
	Match, Outcome string
}

// DefaultVerdicts are the E2E role's verdict lines, read when a project
// sets no [[verdicts]]: proven, and failed for a failed gate. waiting says
// nothing of how the work ended, so it is none.
var DefaultVerdicts = []VerdictRule{
	{Match: E2EVerdict(Proven), Outcome: "proven"},
	{Match: E2EVerdict(Failed), Outcome: "failed_gate"},
}

// Rules compile a project's verdict rules: check has said what is wrong
// with one that does not, which is passed over.
func Rules(rs []VerdictRule) []Rule {
	var out []Rule
	for _, r := range rs {
		re, err := regexp.Compile(r.Match)
		if err != nil || re.SubexpIndex("ticket") < 0 {
			continue
		}
		out = append(out, Rule{re: re, outcome: r.Outcome, ticket: re.SubexpIndex("ticket"), sha: re.SubexpIndex("sha"), agentAt: re.SubexpIndex("agent")})
	}
	return out
}

// FeedLogs reads src's run logs whose blob changed since store last held
// them, and notes what their lines say. A Stale fetch is read and
// returned beside it.
func FeedLogs(ctx context.Context, store Store, src Indexed, r Reading) error {
	blobs, err := src.Blobs(ctx)
	if _, stale := StaleOf(err); err != nil && !stale {
		return err
	}
	files := make([]string, 0, len(blobs))
	for f := range blobs {
		files = append(files, f)
	}
	slices.Sort(files)
	for _, file := range files {
		if e := r.feed(ctx, store, src, file, blobs[file]); e != nil {
			return e
		}
	}
	return err
}

// IDOf is a run log as the index keys it: by its repo and path, since it
// is read from git and has no inode, and no head, since it is read whole.
func IDOf(repo, file string, size int64) fact.FileID {
	return fact.Named(fact.SourceRunLog, repo+":"+file, size, nil)
}

func (r Reading) feed(ctx context.Context, store Store, src Indexed, file, blob string) error {
	state, err := json.Marshal(logState{V: StateVersion, Blob: blob})
	if err != nil {
		return err
	}
	// a log is read whole, so its offset stays 0: an edit that shortens it
	// is no file cut short, and a checkpoint of another format is no
	// offset to go on from
	id := IDOf(r.Repo, file, 0)
	h, ok, err := store.Resume(ctx, id)
	if err != nil {
		return err // the index could not be read: the log is not read again
	}
	if ok && string(h.State) == string(state) {
		return nil
	}
	lines, err := src.Blame(ctx, file)
	if err != nil {
		return err
	}
	var size int64
	for _, l := range lines {
		size += int64(len(l.Text)) + 1
	}
	id.Size = size
	store.Note(id, r.Repo+":"+file, 0, 0, state, r.Facts(file, lines))
	return nil
}

// Facts are what a run log's lines say: each NOW line naming its agent,
// and each line a verdict rule matches that names a ticket. A line with no
// time, or marked process:, says nothing.
func (r Reading) Facts(file string, lines []spec.Blamed) fact.Facts {
	var out fact.Facts
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if l.At.IsZero() || t == "" || strings.Contains(strings.ToLower(t), "process:") {
			continue
		}
		key := lineKey(t)
		if m := nowNamed.FindStringSubmatch(t); m != nil {
			out.RunNows = append(out.RunNows, fact.RunNow{Project: r.Project, Agent: m[1], Ticket: r.Ticket(m[1], m[2]), At: l.At, Offset: key})
		}
		for _, rule := range r.Rules {
			m := rule.re.FindStringSubmatch(t)
			if m == nil {
				continue
			}
			agent := ""
			if rule.agentAt >= 0 {
				agent = m[rule.agentAt]
			}
			ticket := r.Ticket(agent, m[rule.ticket])
			if ticket == "" {
				break
			}
			ref := r.Repo + ":" + file
			if rule.sha >= 0 && m[rule.sha] != "" {
				ref = m[rule.sha]
			}
			out.Outcomes = append(out.Outcomes, fact.Outcome{Ticket: ticket, Kind: rule.outcome, Ref: ref, At: l.At, Offset: key})
			break
		}
	}
	return out
}

// lineKey is a line's text, digested: its key among the log's rows.
func lineKey(text string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(text))
	return int64(h.Sum64() >> 1) //nolint:gosec // shifted under int64's top bit
}

// ticketRef is a ticket as a run log writes it: a GitHub issue or pull
// url, owner/repo#N, a repo's name#N, or a bare #N, N never 0.
var ticketRef = regexp.MustCompile(`https://github\.com/([\w.-]+/[\w.-]+)/(?:issues|pull)/([1-9]\d*)|\b([\w.-]+/[\w.-]+)#([1-9]\d*)\b|\b([\w.-]+)#([1-9]\d*)\b|(?:^|[^\w/#])#([1-9]\d*)\b`)

// Ticket is the first ticket text names, as owner/repo#N: a repo by its
// name alone is one of the project's, and a bare #N is in agent's repo.
// One it can't place is passed over; "" when it names none.
func (r Reading) Ticket(agent, text string) string {
	for _, m := range ticketRef.FindAllStringSubmatch(text, -1) {
		switch {
		case m[1] != "":
			return m[1] + "#" + m[2]
		case m[3] != "":
			return m[3] + "#" + m[4]
		case m[5] != "":
			if full, ok := r.Repos[m[5]]; ok {
				return full + "#" + m[6]
			}
		case m[7] != "":
			if full, ok := r.Agents[agent]; ok {
				return full + "#" + m[7]
			}
		}
	}
	return ""
}
