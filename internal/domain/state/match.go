package state

// Which agent a session record is. The order is the
// design's, and the basename is never one of the ways: two projects with a
// builder each, or a Superset worktree named by its branch, made the
// scaffold's folder-name match claim the wrong session or none.

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-files/confine"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// How is which of the ways matched a record.
type How string

// The ways, in their order.
const (
	ByEnv     How = "SKEIN_AGENT"
	ByMinted  How = "the session id skein minted"
	ByBinding How = "the agent's binding"
	ByPath    How = "the agent's folder"
)

// Match is the agent rd is, and how, or "" for a record no agent matches,
// which is listed and left alone (R2). env is the session's SKEIN_AGENT
// where the reader knows it, "" where it does not. same is asked of a folder
// that may be an agent's in another spelling (alike); nil leaves it unread,
// and no match.
func Match(rd spec.SessionRead, env string, cands []contract.Candidate, same spec.SameFolder) (string, How) {
	if agent, how := matchByID(rd.Record, env, cands); how != "" {
		return agent, how
	}
	return matchByPath(rd.Record.Cwd, cands, same)
}

// matchByID is the agent r is by who it says it is: its SKEIN_AGENT env,
// the session id skein minted, or its binding; "" where none says.
func matchByID(r spec.Session, env string, cands []contract.Candidate) (string, How) {
	if env != "" {
		for _, c := range cands {
			if c.Agent == env {
				return c.Agent, ByEnv
			}
		}
	}
	if r.SessionID != "" {
		for _, c := range cands {
			if c.MintedID != "" && c.MintedID == r.SessionID {
				return c.Agent, ByMinted
			}
		}
	}
	for _, c := range cands {
		if b := c.Binding; b != nil && boundTo(*b, r) {
			return c.Agent, ByBinding
		}
	}
	return "", ""
}

// matchByPath is the agent whose folder is cwd, resolved, or "" for none. One
// that may be cwd in another spelling, unread, is no match.
func matchByPath(cwd string, cands []contract.Candidate, same spec.SameFolder) (string, How) {
	if cwd == "" {
		return "", ""
	}
	at, err := resolved(cwd)
	if err != nil {
		return "", "" // a folder that can't be resolved matches no agent: left alone (R2)
	}
	for _, c := range cands {
		if c.Dir == "" {
			continue
		}
		if d, err := resolved(c.Dir); err == nil && oneFolder(at, d, same) == spec.Yes {
			return c.Agent, ByPath
		}
	}
	return "", ""
}

// boundTo is whether the binding names r: the same session id, or the same
// process, started at the same time.
func boundTo(b Binding, r spec.Session) bool {
	if b.SessionID != "" && b.SessionID == r.SessionID {
		return true
	}
	return b.PID != nil && *b.PID == r.PID && r.PID > 0 && b.PIDStart != "" &&
		spec.SameProcStart(b.PIDStart, r.ProcStart)
}

// errFromHome is a folder written from ~ that reached the matcher unexpanded.
var errFromHome = errors.New("a folder from ~ reached the matcher unexpanded: the home folder is skein's Dirs' to expand")

// errRelative is a folder that reached the matcher relative to nothing it names.
var errRelative = errors.New("a relative folder reached the matcher: it is the caller's to make absolute")

// resolved is path with its links followed, so /tmp/x and /private/tmp/x
// on macOS are one folder; a folder not there yet keeps its linked parent's
// real path. A folder it may not read, a loop of links, or a ..
// among the names not made yet is an error, never the spelling (go-files
// confine.Resolve). A path from ~ or a relative one is an error: every
// folder an agent is matched by comes from a session record or from Dirs,
// absolute, and the matcher never reads the process's working folder, which
// is the Engine's or a command's, not the session's.
func resolved(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return "", errFromHome
	}
	if !filepath.IsAbs(path) {
		return "", errRelative
	}
	return confine.Resolve(path)
}

// oneFolder is whether a and b, resolved, are one folder: by their text, and
// by same where they may be two spellings of one, which only the file system
// can settle.
func oneFolder(a, b string, same spec.SameFolder) spec.Tri {
	switch {
	case a == b:
		return spec.Yes
	case !alike(a, b):
		return spec.No
	case same == nil:
		return spec.Unread
	}
	return same(a, b)
}

// alike is whether a and b may be two spellings of one folder: name by name,
// they differ in letter case alone, or one is a short name.
func alike(a, b string) bool {
	sep := string(filepath.Separator)
	return slices.EqualFunc(strings.Split(a, sep), strings.Split(b, sep), func(x, y string) bool {
		return strings.EqualFold(x, y) || shortName(x) || shortName(y)
	})
}

// shortName is whether name has the shape of the 8.3 name Windows gives a
// folder beside its own, as BUILDE~1 for builder-2: up to 8 characters that
// end in a tilde and a number, and an extension of up to 3. The digits say
// nothing of which folder it is, so only the shape is read here.
func shortName(name string) bool {
	base, ext, _ := strings.Cut(name, ".")
	head, n, ok := strings.Cut(base, "~")
	return ok && head != "" && n != "" && strings.Trim(n, "0123456789") == "" && len(base) <= 8 && len(ext) <= 3
}

// Within is whether path is dir or a folder under it, or may be (Inside): a
// stop then names that session and never closes it, status lists it, not
// hides it, and what deletes keeps the folder.
func Within(path, dir string, same spec.SameFolder) bool {
	return Inside(path, dir, same) != spec.No
}

// Inside is whether path is dir or a folder under it, links followed, and in
// another spelling where same says it is one folder. A side that can't be
// resolved, and a spelling same can't settle, is Unread.
func Inside(path, dir string, same spec.SameFolder) spec.Tri {
	rd, derr := resolved(dir)
	rp, perr := resolved(path)
	if derr != nil || perr != nil {
		return spec.Unread
	}
	rd = strings.TrimSuffix(rd, string(filepath.Separator)) // a root's own
	return oneFolder(upTo(rp, strings.Count(rd, string(filepath.Separator))), rd, same)
}

// upTo is path cut before its separator number depth, counted from 0: the
// folder above it that is as deep as one with depth separators.
func upTo(path string, depth int) string {
	for i := range len(path) {
		if path[i] != filepath.Separator {
			continue
		}
		if depth == 0 {
			return path[:i]
		}
		depth--
	}
	return path
}

// Assign is Match over every record at once: the records each agent has,
// and the records no agent has, which are listed and left alone (R2). A
// record matched by SKEIN_AGENT, the minted id or the binding wins its agent
// outright: the folder is the fallback for an agent nothing stronger
// matched, so another session started in a bound agent's folder is not that
// agent, and never makes it ambiguous. envOf is a record's
// SKEIN_AGENT where the reader knows it; nil where it knows none. same is
// Match's.
func Assign(reads []spec.SessionRead, envOf func(spec.SessionRead) string, cands []contract.Candidate, same spec.SameFolder) (map[string][]spec.SessionRead, []spec.SessionRead) {
	agents := make([]string, len(reads))
	folder := make([]bool, len(reads))
	bound := map[string]bool{}
	for i, rd := range reads {
		env := ""
		if envOf != nil {
			env = envOf(rd)
		}
		var how How
		agents[i], how = Match(rd, env, cands, same)
		folder[i] = how == ByPath
		if agents[i] != "" && !folder[i] {
			bound[agents[i]] = true
		}
	}
	mine := map[string][]spec.SessionRead{}
	var none []spec.SessionRead
	for i, rd := range reads {
		if agents[i] == "" || (folder[i] && bound[agents[i]]) {
			none = append(none, rd)
			continue
		}
		mine[agents[i]] = append(mine[agents[i]], rd)
	}
	return mine, none
}
