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
	// dayLog is a day's run log, named by its date.
	dayLog = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}\.md$`)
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
// a link or a file past spec.RunLogMost is an error naming it.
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
	out, err := run(ctx, repo+" "+file, "api", contentsURL(repo, file)+"?ref="+commit)
	if err != nil {
		if strings.Contains(err.Error(), "(HTTP 404)") {
			return spec.RunLogFile{Commit: commit}, nil
		}
		return spec.RunLogFile{}, transient(err)
	}
	var v struct {
		Type, Encoding, Content, SHA string
		Size                         int
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return spec.RunLogFile{}, fmt.Errorf("gh answered for %s in %s with no file: %w", file, repo, errors.Join(spec.ErrRunLogTransient, err))
	}
	switch {
	case v.Type != "file":
		return spec.RunLogFile{}, fmt.Errorf("%s in %s is a %s, not a file: a run log is written only as a file", file, repo, v.Type)
	case v.Size > spec.RunLogMost || v.Encoding != "base64":
		return spec.RunLogFile{}, fmt.Errorf("%s in %s is %d bytes, past the %d the forge reads whole: start another log", file, repo, v.Size, spec.RunLogMost)
	}
	text, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(v.Content, "\n", ""))
	if err != nil {
		return spec.RunLogFile{}, fmt.Errorf("gh answered for %s in %s with content it could not decode: %w", file, repo, err)
	}
	return spec.RunLogFile{Text: string(text), Version: v.SHA, Commit: commit}, nil
}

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

// PutRunLog writes p.Text as p.File on its repo's default branch, over the
// version p.Over names, and is the commit GitHub made. The path is fenced
// to the runs folder before anything is sent, the branch is the one GitHub
// names the default, and the contents API has no force.
func (r Reader) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	switch err := InRuns(p.Runs, p.File); {
	case err != nil:
		return "", err
	case !repoRef.MatchString(p.Repo):
		return "", fmt.Errorf("%q is not a repo like owner/name", p.Repo)
	case len(p.Text) > spec.RunLogMost:
		return "", fmt.Errorf("%s would be %d bytes, past the %d the forge writes whole: start another log", p.File, len(p.Text), spec.RunLogMost)
	case p.Over != "" && !commitSHA.MatchString(p.Over):
		return "", fmt.Errorf("%q is not the version of %s the line was added to", p.Over, p.File)
	case strings.TrimSpace(p.Message) == "":
		return "", errors.New("a run log's commit needs a message naming whose line it is")
	}
	branch, err := r.DefaultBranch(ctx, p.Repo)
	if err != nil {
		return "", err
	}
	body := map[string]string{"message": p.Message, "content": base64.StdEncoding.EncodeToString([]byte(p.Text)), "branch": branch}
	if p.Over != "" {
		body["sha"] = p.Over
	}
	in, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	out, err := putContents(ctx, p.Repo+" "+p.File, contentsURL(p.Repo, p.File), in)
	if err != nil {
		return "", putRefused(err, p.Repo, branch, p.File)
	}
	var v struct {
		Commit struct{ SHA string } `json:"commit"`
	}
	if err := json.Unmarshal(out, &v); err != nil || !commitSHA.MatchString(v.Commit.SHA) {
		return "", fmt.Errorf("GitHub took the write to %s in %s and named no commit: %w", p.File, p.Repo, spec.ErrRunLogTransient)
	}
	return v.Commit.SHA, nil
}

// putContents is the forge's one write: gh api -X PUT of one contents path,
// its body on stdin. Anything else is refused before gh runs.
func putContents(ctx context.Context, what, path string, body []byte) ([]byte, error) {
	args := []string{"api", "-X", "PUT", path, "--input", "-"} //nolint:goconst // written out: the repo's forge guard reads the write's words as literals here alone
	if why := contentsPut(args); why != "" {
		return nil, errors.New(why)
	}
	return gh(ctx, "write", what, body, args)
}

// contentsPut is what is wrong with args as the run log's write, "" for it:
// exactly gh api -X PUT repos/<owner>/<name>/contents/<a clean path> --input -.
func contentsPut(args []string) string {
	if len(args) != 6 || args[0] != "api" || args[1] != "-X" || args[2] != "PUT" || args[4] != "--input" || args[5] != "-" {
		return fmt.Sprintf("gh %s is not the run log's contents write", strings.Join(args, " "))
	}
	rest, ok := strings.CutPrefix(args[3], "repos/")
	parts := strings.SplitN(rest, "/", 4)
	if !ok || len(parts) != 4 || parts[2] != "contents" || !repoRef.MatchString(parts[0]+"/"+parts[1]) || !cleanPath(parts[3]) {
		return fmt.Sprintf("gh api -X PUT %s is not a contents path the forge writes", args[3])
	}
	return ""
}

// moved is GitHub's words for a write over a version that is not the
// file's: a sha that does not match, or none where the file is there now.
var moved = regexp.MustCompile(`does not match|wasn't supplied|is at [0-9a-f]{7,}`)

// putRefused is err, the write's failure, as the writer acts on it: a 409
// or 422 on a moved file is spec.ErrRunLogMoved; any other, a branch's
// rule among them, is named with GitHub's words, never skipped.
func putRefused(err error, repo, branch, file string) error {
	msg := err.Error()
	if (strings.Contains(msg, "(HTTP 409)") || strings.Contains(msg, "(HTTP 422)")) && moved.MatchString(msg) {
		return fmt.Errorf("%s in %s: %w", file, repo, spec.ErrRunLogMoved)
	}
	return fmt.Errorf("GitHub refused the run log's write to %s on %s's %s: %w", file, repo, branch, transient(err))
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
