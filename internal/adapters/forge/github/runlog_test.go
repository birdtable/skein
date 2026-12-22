package github

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

const (
	headSHA = "1111111111111111111111111111111111111111"
	blobSHA = "2222222222222222222222222222222222222222"
	madeSHA = "3333333333333333333333333333333333333333"

	treeSHA    = "4444444444444444444444444444444444444444"
	newTreeSHA = "5555555555555555555555555555555555555555"
)

// forgeAt is a gh that answers as GitHub does for acme/hq, whose default
// branch is trunk, and keeps each call's arguments, one a line, in calls,
// and the bodies it was sent in body (the blob), body+".tree", body+".commit"
// and body+".ref". put is its answer to the move of trunk's ref, the last step.
func forgeAt(t *testing.T, put ghAnswer) (calls, body string) {
	t.Helper()
	dir := isolate.TempDir(t)
	calls, body = filepath.Join(dir, "calls"), filepath.Join(dir, "body")
	at, cut := "?ref="+headSHA, " --jq "+fileShape
	put.Body = body + ".ref"
	routes := map[string]ghAnswer{
		"api repos/acme/hq":                                                  {Out: `{"default_branch":"trunk"}`},
		"api repos/acme/hq/git/ref/heads/trunk":                              {Out: `{"object":{"sha":"` + headSHA + `"}}`},
		"api repos/acme/hq/contents/docs/runs/link/2026-12-09.md" + at + cut: {Out: `{"type":"symlink","sha":"` + blobSHA + `","size":17}`},
		"api repos/acme/hq/contents/docs/runs/big/2026-12-09.md" + at + cut:  {Out: `{"type":"file","sha":"` + blobSHA + `","size":2000000}`},
		"api repos/acme/hq/contents/docs/runs/new/2026-12-09.md" + at + cut:  {Err: "gh: Not Found (HTTP 404)", Code: 1},
		"api repos/acme/hq/contents/" + testDayLog + at + cut:                {Out: `{"type":"file","sha":"` + blobSHA + `","size":17}`},
		rawBlob: {Out: "NOW (hub): first"},
		"api repos/acme/hq/git/commits/" + headSHA:                  {Out: `{"sha":"` + headSHA + `","tree":{"sha":"` + treeSHA + `"}}`},
		"api -X POST repos/acme/hq/git/blobs --input -":             {Out: `{"sha":"` + blobSHA + `"}`, Body: body},
		"api -X POST repos/acme/hq/git/trees --input -":             {Out: `{"sha":"` + newTreeSHA + `"}`, Body: body + ".tree"},
		"api -X POST repos/acme/hq/git/commits --input -":           {Out: `{"sha":"` + madeSHA + `"}`, Body: body + ".commit"},
		"api -X PATCH repos/acme/hq/git/refs/heads/trunk --input -": put,
	}
	b, err := json.Marshal(routes)
	if err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(dir, "routes.json")
	if err := os.WriteFile(table, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", standin.Place(t, dir, "gh"))
	t.Setenv("SKEIN_FAKE_GH_ROUTES", table)
	t.Setenv("SKEIN_FAKE_GH_CALLS", calls)
	return calls, body
}

// testDayLog is the day's log forgeAt serves.
const testDayLog = "docs/runs/2026-12-09.md"

// rawBlob is the read of blobSHA's bytes as they are.
const rawBlob = "api -H Accept: application/vnd.github.raw+json repos/acme/hq/git/blobs/" + blobSHA

// ghAnswer is the stand-in gh's answer to one call (standin's ghRoute).
type ghAnswer struct {
	Out  string `json:"out,omitempty"`
	Err  string `json:"err,omitempty"`
	Code int    `json:"code,omitempty"`
	Body string `json:"body,omitempty"`
}

// A day's log is read at the default branch's head commit, never at the
// branch's name, and written whole as a commit on that commit through the
// git data API: a blob, a tree over the head's tree, a commit, and the
// branch's ref moved to it without force.
//
// What it costs when this fails: a read served from before the last write
// sends its old text back and a line another seat wrote is lost, or the
// write lands on a branch nobody reads, or is forced over another's.
func TestARunLogIsReadAtTheHeadCommitAndWrittenOnTopOfIt(t *testing.T) { //nolint:paralleltest // serial: forgeAt sets SKEIN_GH
	file := testDayLog
	calls, body := forgeAt(t, ghAnswer{Out: `{"object":{"sha":"` + madeSHA + `"}}`})
	got, err := Reader{}.RunLog(t.Context(), "acme/hq", file, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != (spec.RunLogFile{Text: "NOW (hub): first\n", Version: blobSHA, Commit: headSHA}) {
		t.Errorf("read %+v", got)
	}
	commit, err := Reader{}.PutRunLog(t.Context(), spec.RunLogPut{Repo: "acme/hq", Runs: "docs/runs", File: file,
		Text: got.Text + "NOW (builder-2): second\n", Parent: got.Commit, Message: "runs: builder-2"})
	if err != nil || commit != madeSHA {
		t.Fatalf("wrote %q, %v; want %s", commit, err, madeSHA)
	}
	read := func(suffix string, into any) {
		t.Helper()
		b, err := os.ReadFile(body + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatal(err)
		}
	}
	var blob struct{ Content, Encoding string }
	read("", &blob)
	text, _ := base64.StdEncoding.DecodeString(blob.Content) // a bad body reads as the wrong text below
	if blob.Encoding != "base64" || string(text) != "NOW (hub): first\nNOW (builder-2): second\n" {
		t.Errorf("blob %q as %s", text, blob.Encoding)
	}
	var tree struct {
		BaseTree string `json:"base_tree"`
		Tree     []struct{ Path, Mode, Type, SHA string }
	}
	read(".tree", &tree)
	if tree.BaseTree != treeSHA || len(tree.Tree) != 1 || tree.Tree[0] != (struct{ Path, Mode, Type, SHA string }{file, "100644", "blob", blobSHA}) {
		t.Errorf("tree %+v", tree)
	}
	var made struct {
		Message, Tree string
		Parents       []string
	}
	read(".commit", &made)
	if made.Message != "runs: builder-2" || made.Tree != newTreeSHA || len(made.Parents) != 1 || made.Parents[0] != headSHA {
		t.Errorf("commit %+v", made)
	}
	var ref struct {
		SHA   string
		Force bool
	}
	read(".ref", &ref)
	if ref.SHA != madeSHA || ref.Force {
		t.Errorf("ref moved to %+v, want %s unforced", ref, madeSHA)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), "-X PATCH repos/acme/hq/git/refs/heads/trunk") || strings.Contains(string(b), "contents/"+file+" -X") {
		t.Errorf("calls:\n%s", b)
	}
}

// A day's log of 900 KB is read whole: its size and version are asked for
// without its content, and its bytes as they are, since the content in
// base64 is past what gh may write.
//
// What it costs when this fails: the run log stops taking lines for the rest
// of the day once it is about 760 KB.
func TestARunLogPastWhatItsBase64FitsIsReadWhole(t *testing.T) { //nolint:paralleltest // serial: forgeAt sets SKEIN_GH
	file := testDayLog
	forgeAt(t, ghAnswer{})
	big := strings.Repeat("NOW (builder-2): a line of a long day\n", 900_000/38)
	table := os.Getenv("SKEIN_FAKE_GH_ROUTES")
	var routes map[string]ghAnswer
	b, err := os.ReadFile(table)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &routes); err != nil {
		t.Fatal(err)
	}
	contents := "api repos/acme/hq/contents/" + file + "?ref=" + headSHA
	size := strconv.Itoa(len(big))
	// the whole answer, content and all, as GitHub gives it uncut
	routes[contents] = ghAnswer{Out: `{"type":"file","encoding":"base64","content":"` + base64.StdEncoding.EncodeToString([]byte(big)) + `","sha":"` + blobSHA + `","size":` + size + `}`}
	routes[contents+" --jq "+fileShape] = ghAnswer{Out: `{"type":"file","sha":"` + blobSHA + `","size":` + size + `}`}
	routes[rawBlob] = ghAnswer{Out: strings.TrimSuffix(big, "\n")}
	if b, err = json.Marshal(routes); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(table, b, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Reader{}.RunLog(t.Context(), "acme/hq", file, "")
	if err != nil || got.Text != big || got.Version != blobSHA {
		t.Errorf("read %d bytes of %d, version %q, %v", len(got.Text), len(big), got.Version, err)
	}

	// Past what the forge writes it is refused as full, its text still read.
	big += big
	routes[contents+" --jq "+fileShape] = ghAnswer{Out: `{"type":"file","sha":"` + blobSHA + `","size":` + strconv.Itoa(len(big)) + `}`}
	routes[rawBlob] = ghAnswer{Out: strings.TrimSuffix(big, "\n")}
	if b, err = json.Marshal(routes); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(table, b, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = Reader{}.RunLog(t.Context(), "acme/hq", file, "")
	if !errors.Is(err, spec.ErrRunLogFull) || got.Text != big {
		t.Errorf("a full log: read %d bytes of %d, %v", len(got.Text), len(big), err)
	}
}

// A 409 or 422 that says the ref is not a fast-forward is ErrRunLogMoved, for the writer to read
// again; any other refusal, a branch's rule among them, is named with
// GitHub's words and is not ErrRunLogMoved.
//
// What it costs when this fails: a line meets a busy log and is dropped,
// or a branch rule's refusal is retried as a race and its words are lost.
func TestARunLogWriteOverAMovedBranchIsToldFromARefusal(t *testing.T) { //nolint:paralleltest // serial: forgeAt sets SKEIN_GH
	file := testDayLog
	for _, c := range []struct {
		say   string
		moved bool
	}{
		{"gh: Update is not a fast forward (HTTP 422)", true},
		{"gh: Reference update failed: not a fast-forward (HTTP 409)", true},
		{"gh: Repository rule violations found: Changes must be made through a pull request. (HTTP 409)", false},
		{"gh: Resource not accessible by integration (HTTP 403)", false},
	} {
		forgeAt(t, ghAnswer{Err: c.say, Code: 1})
		_, err := Reader{}.PutRunLog(t.Context(), spec.RunLogPut{Repo: "acme/hq", Runs: "docs/runs", File: file, Text: "x\n", Parent: headSHA, Message: "runs: hub"})
		switch {
		case err == nil:
			t.Errorf("%s: the write passed", c.say)
		case errors.Is(err, spec.ErrRunLogMoved) != c.moved:
			t.Errorf("%s: moved is %v, want %v: %v", c.say, !c.moved, c.moved, err)
		case !c.moved && !strings.Contains(err.Error(), strings.TrimPrefix(c.say, "gh: ")):
			t.Errorf("%s: the refusal lost GitHub's words: %v", c.say, err)
		}
	}
}

// A path outside the runs folder, in any spelling, is refused before gh
// runs at all; a link, a folder and a file past what the forge reads whole
// are refused by name.
//
// What it costs when this fails: the run log's write passes no hook of the
// run repo's, so this fence is the only one; a path past it rewrites the
// roster, a script or a workflow with no gate seeing it.
func TestARunLogPathOutsideTheRunsFolderNeverLeavesTheMachine(t *testing.T) { //nolint:paralleltest // serial: forgeAt sets SKEIN_GH
	calls, _ := forgeAt(t, ghAnswer{Out: `{"object":{"sha":"` + madeSHA + `"}}`})
	for _, c := range []struct{ runs, file string }{
		{"docs/runs", "skein.toml"},
		{"docs/runs", "../2026-12-09.md"},
		{"docs/runs", "docs/runs/../../skein.toml"},
		{"docs/runs", "docs/runs/../2026-12-09.md"},
		{"docs/runs", "docs/runs/./2026-12-09.md"},
		{"docs/runs", "/docs/runs/2026-12-09.md"},
		{"docs/runs", "docs/runs//2026-12-09.md"},
		{"docs/runs", "docs/runs/%2e%2e/2026-12-09.md"},
		{"docs/runs", "docs/runs%2F2026-12-09.md"},
		{"docs/runs", "docs/runs/a%2Fb/2026-12-09.md"},
		{"docs/runs", `docs/runs/a\..\2026-12-09.md`},
		{"docs/runs", "docs/runs/.github/2026-12-09.md"},
		{"docs/runs", "docs/runs/a/b/2026-12-09.md"},
		{"docs/runs", "docs/runs/link -> ../../skein.toml"},
		{"docs/runs", "docs/runs/2026-12-09.md/x"},
		{"docs/runs", "docs/runs/notes.md"},
		{"docs/runs", "docs/runs/2026-12-09.sh"},
		{"docs/runs", "docs/runs/2026-12-09.md?ref=other"},
		{"docs/runs", "docs/runs/2026-12-09_2.md"},
		{"docs/runs", "docs/runs/2026-12-09_02_03.md"},
		{"docs/runs", "docs/runsx/2026-12-09.md"},
		{"docs/runs", "docs/runs"},
		{"", "2026-12-09.md"},
		{"..", "../2026-12-09.md"},
		{"/docs/runs", "/docs/runs/2026-12-09.md"},
		{"docs/../.github", "docs/../.github/2026-12-09.md"},
	} {
		if _, err := (Reader{}).PutRunLog(t.Context(), spec.RunLogPut{Repo: "acme/hq", Runs: c.runs, File: c.file, Text: "x\n", Message: "runs: hub"}); err == nil {
			t.Errorf("runs %q, file %q was written", c.runs, c.file)
		}
	}
	if b, err := os.ReadFile(calls); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("gh ran for a path outside the runs folder:\n%s", b)
	}
	for _, c := range []struct{ file, says string }{
		{"docs/runs/link/2026-12-09.md", "symlink, not a file"},
		{"docs/runs/big/2026-12-09.md", "past the"},
	} {
		if _, err := (Reader{}).RunLog(t.Context(), "acme/hq", c.file, ""); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want it refused as %q", c.file, err, c.says)
		}
	}
	if got, err := (Reader{}).RunLog(t.Context(), "acme/hq", "docs/runs/new/2026-12-09.md", ""); err != nil || got != (spec.RunLogFile{Commit: headSHA}) {
		t.Errorf("a day the branch lacks read %+v, %v; want none at %s", got, err, headSHA)
	}
	for _, ref := range []string{"main", "refs/heads/main", "HEAD", "1111111"} {
		if _, err := (Reader{}).RunLog(t.Context(), "acme/hq", "docs/runs/2026-12-09.md", ref); err == nil {
			t.Errorf("a read at %q passed: a run log is read at a commit alone", ref)
		}
	}
	if _, err := (Reader{}).PutRunLog(t.Context(), spec.RunLogPut{Repo: "acme/hq", Runs: "docs/runs", File: "docs/runs/2026-12-09.md", Text: strings.Repeat("x", spec.RunLogMost+1), Message: "runs: hub"}); err == nil || !strings.Contains(err.Error(), "past the") {
		t.Errorf("a log past the limit: %v, want it refused by name", err)
	}
}

// The words GitHub and gh use for a failure that passes (a cut-short
// answer, a 5xx, no answer in time) are marked as one, which the run log's
// writer tries again; a refusal, a 404 and a moved file are not.
//
// What it costs when this fails: a NOW line is lost to a single bad answer,
// or a rule that refuses it is hammered as if it passed.
func TestAFailureThatPassesIsMarkedAndARefusalIsNot(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string]bool{
		"gh could not write x: unexpected end of JSON input":          true,
		"gh could not write x: gh: Bad Gateway (HTTP 502)":            true,
		"gh could not read x: no answer in 20s, so it was ended":      true,
		"gh could not write x: Repository rule violations (HTTP 422)": false,
		"gh could not read x: gh: Not Found (HTTP 404)":               false,
	} {
		if got := errors.Is(transient(errors.New(msg)), spec.ErrRunLogTransient); got != want {
			t.Errorf("%q marked %v, want %v", msg, got, want)
		}
	}
}
