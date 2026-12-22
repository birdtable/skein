package github

// The run logs, read at a commit and written to the default branch: the
// forge's one write. A write passes no hook of the run repo's, so
// neither its push gate nor its phase sees it: the fence on the path, a
// day's log in the roster's runs folder and nothing else, is what keeps it
// to the run log, and it is checked before anything leaves the machine.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	// segment is one folder's or file's name in a path the forge is sent:
	// no dot first, so no . or .., and nothing a URL or a shell reads
	// otherwise: no %, no backslash, no space.
	segment = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,99}$`)
	// dayLog is a day's run log, named by its date, or a further file of the
	// day, _02 on, once the one before it was full.
	dayLog = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}(_[0-9]{2})?\.md$`)
	// commitSHA is a full commit name, as a read at a commit takes.
	commitSHA = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

// InRuns is nil for file, a day's log in the runs folder runs or in one
// folder below it (a team's), and says why for any other path.
func InRuns(runs, file string) error {
	if !cleanPath(runs) {
		return fmt.Errorf("%q is not a runs folder below the repo's top", runs)
	}
	rest, ok := strings.CutPrefix(file, runs+"/")
	parts := strings.Split(rest, "/")
	switch {
	case !ok || len(parts) > 2 || !dayLog.MatchString(parts[len(parts)-1]):
		return fmt.Errorf("%q is not a run log in %s: the forge writes only a day's log there, <date>.md or <team>/<date>.md", file, runs)
	case len(parts) == 2 && !segment.MatchString(parts[0]):
		return fmt.Errorf("%q is not a run log in %s: %q is not a team's folder", file, runs, parts[0])
	}
	return nil
}

// cleanPath is whether p is a path of plain segments, relative, with no
// dot segment, no empty one and nothing encoded.
func cleanPath(p string) bool {
	if p == "" {
		return false
	}
	for s := range strings.SplitSeq(p, "/") {
		if !segment.MatchString(s) {
			return false
		}
	}
	return true
}

// contentsURL is the contents API's path for file in repo; file is clean.
func contentsURL(repo, file string) string {
	return "repos/" + repo + "/contents/" + file
}

// RunLog is file in repo at commit, or at the default branch's head commit
// where commit is "". A file the commit lacks is its Commit alone; a folder,
// a link or a file past spec.RunLogMost is an error naming it; that last one,
// spec.ErrRunLogFull, comes with the file's text where it is at most
// wholeMost, so a writer can see which of its lines the file holds.
func (r Reader) RunLog(ctx context.Context, repo, file, commit string) (spec.RunLogFile, error) {
	switch {
	case !repoRef.MatchString(repo):
		return spec.RunLogFile{}, fmt.Errorf("%q is not a repo like owner/name", repo)
	case !cleanPath(file):
		return spec.RunLogFile{}, fmt.Errorf("%q is not a path in a repo the forge reads", file)
	case commit != "" && !commitSHA.MatchString(commit):
		return spec.RunLogFile{}, fmt.Errorf("%q is not a commit: a run log is read at a commit, never at a branch's name", commit)
	}
	if commit == "" {
		head, err := r.head(ctx, repo)
		if err != nil {
			return spec.RunLogFile{}, err
		}
		commit = head
	}
	// What the file is, without its content: the whole answer in base64 is a
	// third larger than the file, past what gh may write for a long day's log.
	out, err := run(ctx, repo+" "+file, "api", contentsURL(repo, file)+"?ref="+commit, "--jq", fileShape)
	if err != nil {
		if strings.Contains(err.Error(), "(HTTP 404)") {
			return spec.RunLogFile{Commit: commit}, nil
		}
		return spec.RunLogFile{}, transient(err)
	}
	var v struct {
		Type, SHA string
		Size      int
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return spec.RunLogFile{}, fmt.Errorf("gh answered for %s in %s with no file: %w", file, repo, errors.Join(spec.ErrRunLogTransient, err))
	}
	switch {
	case v.Type != "file":
		return spec.RunLogFile{}, fmt.Errorf("%s in %s is a %s, not a file: a run log is written only as a file", file, repo, v.Type)
	case v.Size > wholeMost:
		return spec.RunLogFile{Commit: commit}, past(file, repo, v.Size)
	case !commitSHA.MatchString(v.SHA):
		return spec.RunLogFile{}, fmt.Errorf("gh answered for %s in %s with no version: %w", file, repo, spec.ErrRunLogTransient)
	}
	text, err := run(ctx, repo+" "+file, "api", "-H", rawAccept, "repos/"+repo+"/git/blobs/"+v.SHA)
	if err != nil {
		return spec.RunLogFile{}, transient(err)
	}
	if v.Size > spec.RunLogMost {
		return spec.RunLogFile{Text: string(text), Version: v.SHA, Commit: commit}, past(file, repo, v.Size)
	}
	return spec.RunLogFile{Text: string(text), Version: v.SHA, Commit: commit}, nil
}

// rawAccept asks for a blob's bytes as they are.
const rawAccept = "Accept: application/vnd.github.raw+json"

// wholeMost is the largest full log whose text is still read, for the lines
// it holds: past it, a line a lost write left there is written again.
const wholeMost = 8 << 20

// past is file's size refused as more than a run log takes.
func past(file, repo string, size int) error {
	return fmt.Errorf("%s in %s is %d bytes, past the %d the forge writes: %w", file, repo, size, spec.RunLogMost, spec.ErrRunLogFull)
}

// fileShape is jq's cut of the contents API's answer: a folder's is a list.
const fileShape = `if type=="array" then {type:"dir"} else {type,sha,size} end`

// head is the commit repo's default branch is at.
func (r Reader) head(ctx context.Context, repo string) (string, error) {
	branch, err := r.DefaultBranch(ctx, repo)
	if err != nil {
		return "", err
	}
	out, err := run(ctx, repo+" "+branch, "api", "repos/"+repo+"/git/ref/heads/"+url.PathEscape(branch))
	if err != nil {
		return "", transient(err)
	}
	var v struct {
		Object struct{ SHA string } `json:"object"`
	}
	if err := json.Unmarshal(out, &v); err != nil || !commitSHA.MatchString(v.Object.SHA) {
		return "", fmt.Errorf("gh answered for %s's %s with no commit: %w", repo, branch, spec.ErrRunLogTransient)
	}
	return v.Object.SHA, nil
}

// PutRunLog writes p.Text as p.File on its repo's default branch, as one
// commit on top of p.Parent, and is the commit GitHub made. It goes through
// the git data API (a blob, a tree, a commit, then the branch moved to it),
// since the contents API answers HTTP 500 to a file past about 136 KB. The
// path is fenced to the runs folder before anything is sent, the branch is
// the one GitHub names the default, and the move is never forced: a branch
// that has gone on from p.Parent is spec.ErrRunLogMoved.
func (r Reader) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	switch err := InRuns(p.Runs, p.File); {
	case err != nil:
		return "", err
	case !repoRef.MatchString(p.Repo):
		return "", fmt.Errorf("%q is not a repo like owner/name", p.Repo)
	case len(p.Text) > spec.RunLogMost:
		return "", fmt.Errorf("%s would be %d bytes, past the %d the forge writes whole: start another log", p.File, len(p.Text), spec.RunLogMost)
	case !commitSHA.MatchString(p.Parent):
		return "", fmt.Errorf("%q is not the commit %s was read at", p.Parent, p.File)
	case strings.TrimSpace(p.Message) == "":
		return "", errors.New("a run log's commit needs a message naming whose line it is")
	}
	branch, err := r.DefaultBranch(ctx, p.Repo)
	if err != nil {
		return "", err
	}
	base := "repos/" + p.Repo + "/git/"
	tree, err := baseTree(ctx, p.Repo, p.Parent)
	if err != nil {
		return "", err
	}
	blob, err := sendData(ctx, p, base+"blobs", map[string]any{"content": base64.StdEncoding.EncodeToString([]byte(p.Text)), "encoding": "base64"})
	if err != nil {
		return "", err
	}
	made, err := sendData(ctx, p, base+"trees", map[string]any{"base_tree": tree,
		"tree": []map[string]string{{"path": p.File, "mode": "100644", "type": "blob", "sha": blob}}})
	if err != nil {
		return "", err
	}
	commit, err := sendData(ctx, p, base+"commits", map[string]any{"message": p.Message, "tree": made, "parents": []string{p.Parent}})
	if err != nil {
		return "", err
	}
	if _, err := sendData(ctx, p, base+"refs/heads/"+url.PathEscape(branch), map[string]any{"sha": commit, "force": false}); err != nil {
		return "", err
	}
	return commit, nil
}

// baseTree is the tree of commit in repo, which the new commit's tree is
// the old one changed in one file.
func baseTree(ctx context.Context, repo, commit string) (string, error) {
	out, err := run(ctx, repo+" "+commit, "api", "repos/"+repo+"/git/commits/"+commit)
	if err != nil {
		return "", transient(err)
	}
	var v struct {
		Tree struct{ SHA string } `json:"tree"`
	}
	if err := json.Unmarshal(out, &v); err != nil || !commitSHA.MatchString(v.Tree.SHA) {
		return "", fmt.Errorf("gh answered for commit %s in %s with no tree: %w", commit, repo, spec.ErrRunLogTransient)
	}
	return v.Tree.SHA, nil
}

// sendData is one step of the write, body sent to route, and the sha GitHub
// names in its answer: a blob's, a tree's, a commit's, or the ref's object.
func sendData(ctx context.Context, p spec.RunLogPut, route string, body map[string]any) (string, error) {
	in, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	out, err := putData(ctx, p.Repo+" "+p.File, route, in)
	if err != nil {
		return "", putRefused(err, p.Repo, p.File)
	}
	var v struct {
		SHA    string
		Object struct{ SHA string }
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("GitHub took a step of the write to %s in %s and named no sha: %w", p.File, p.Repo, errors.Join(spec.ErrRunLogTransient, err))
	}
	if v.SHA == "" {
		v.SHA = v.Object.SHA
	}
	if !commitSHA.MatchString(v.SHA) {
		return "", fmt.Errorf("GitHub took a step of the write to %s in %s and named no sha: %w", p.File, p.Repo, spec.ErrRunLogTransient)
	}
	return v.SHA, nil
}

// putData is the forge's one write: gh api of one git data path, POST for a
// blob, a tree or a commit and PATCH for the branch's ref, its body on
// stdin. Anything else is refused before gh runs.
func putData(ctx context.Context, what, path string, body []byte) ([]byte, error) {
	method := "POST"
	if strings.Contains(path, "/git/refs/") {
		method = "PATCH"
	}
	args := []string{"api", "-X", method, path, "--input", "-"} //nolint:goconst // written out: the repo's forge guard reads the write's words as literals here alone
	if why := dataWrite(args); why != "" {
		return nil, errors.New(why)
	}
	return gh(ctx, "write", what, body, args)
}

// dataPath is a git data path the forge writes: blobs, trees, commits or
// one branch's ref, below repos/<owner>/<name>/git/.
var dataPath = regexp.MustCompile(`^repos/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/git/(blobs|trees|commits|refs/heads/[A-Za-z0-9_.%-]+)$`)

// dataWrite is what is wrong with args as the run log's write, "" for it:
// exactly gh api -X POST (blobs, trees, commits) or -X PATCH (a branch's
// ref) repos/<owner>/<name>/git/<that> --input -.
func dataWrite(args []string) string {
	if len(args) != 6 || args[0] != "api" || args[1] != "-X" || args[4] != "--input" || args[5] != "-" {
		return fmt.Sprintf("gh %s is not the run log's data write", strings.Join(args, " "))
	}
	m := dataPath.FindStringSubmatch(args[3])
	method := "POST"
	if m != nil && strings.HasPrefix(m[2], "refs/") {
		method = "PATCH"
	}
	if m == nil || !repoRef.MatchString(m[1]) || args[2] != method {
		return fmt.Sprintf("gh api -X %s %s is not a git data path the forge writes", args[2], args[3])
	}
	return ""
}

// notFastForward is GitHub's words for a ref move over a branch that has
// gone on from the commit the new one stands on.
var notFastForward = regexp.MustCompile(`(?i)not a fast.forward`)

// putRefused is err, a step's failure, as the writer acts on it: a 409 or
// 422 that says the branch is not a fast-forward is spec.ErrRunLogMoved; any
// other, a branch's rule among them, is named with GitHub's words, never
// skipped.
func putRefused(err error, repo, file string) error {
	msg := err.Error()
	if (strings.Contains(msg, "(HTTP 409)") || strings.Contains(msg, "(HTTP 422)")) && notFastForward.MatchString(msg) {
		return fmt.Errorf("%s in %s: %w", file, repo, spec.ErrRunLogMoved)
	}
	return fmt.Errorf("GitHub refused the run log's write to %s in %s: %w", file, repo, transient(err))
}

// passes is what a failure that goes away says: no answer in time, a 5xx,
// an answer cut short.
var passes = regexp.MustCompile(`\(HTTP 5[0-9][0-9]\)|no answer in|unexpected end of JSON input|unexpected EOF|connection (reset|refused)|i/o timeout|TLS handshake timeout`)

// transient is err marked spec.ErrRunLogTransient where its words are one
// that passes, and err as it was otherwise.
func transient(err error) error {
	if err != nil && passes.MatchString(err.Error()) {
		return errors.Join(spec.ErrRunLogTransient, err)
	}
	return err
}
