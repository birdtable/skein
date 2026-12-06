package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	ledgerpkg "github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// legacyMain is a made-up old skein that predates the chain: up --apply writes a ledger line
// holding the wall clock and the folder it ran in, as a real one does, and refuses unless the
// fakes it was handed exist.
const legacyMain = `package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func main() {
	for _, k := range []string{"SKEIN_TMUX", "SKEIN_CLAUDE"} {
		if _, err := os.Stat(os.Getenv(k)); err != nil {
			fmt.Fprintln(os.Stderr, k, err)
			os.Exit(1)
		}
	}
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", "acme")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		os.Exit(1)
	}
	wd, _ := os.Getwd()
	line := fmt.Sprintf("{\"at\":%q,\"folder\":%q,\"args\":%q}\n", time.Now().Format(time.RFC3339Nano), wd, os.Args[1:])
	if err := os.WriteFile(filepath.Join(dir, "runs.jsonl"), []byte(line), 0o600); err != nil {
		os.Exit(1)
	}
}
`

// legacyChainedMain is a made-up old skein that chains: up --apply writes two lines sealed by its
// own internal/facts/ledger, each with the wall clock and a fresh UUID.
const legacyChainedMain = `package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"example.com/skein/internal/facts/ledger"
)

func main() {
	for _, k := range []string{"SKEIN_TMUX", "SKEIN_CLAUDE"} {
		if _, err := os.Stat(os.Getenv(k)); err != nil {
			fmt.Fprintln(os.Stderr, k, err)
			os.Exit(1)
		}
	}
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", "acme")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		os.Exit(1)
	}
	wd, _ := os.Getwd()
	var out []byte
	prev := ledger.Genesis
	for i := int64(1); i <= 2; i++ {
		id := make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			os.Exit(1)
		}
		l, err := ledger.Seal(prev, ledger.Line{
			Schema: 3, At: time.Now().UTC(), Folder: wd, Seq: i,
			Reason: fmt.Sprintf("session %x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]),
		})
		if err != nil {
			os.Exit(1)
		}
		prev = l.Hash
		out = append(out, ledger.Marshal(l)...)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs.jsonl"), out, 0o600); err != nil {
		os.Exit(1)
	}
}
`

// legacyLedger is that made-up release's own ledger package. Its Seal is not today's: a salt in
// the digest and the line as it comes from Marshal, not RFC 8785's form, as a release of its own
// could have, so a script that seals with this tree's code makes a log its own Verify refuses.
const legacyLedger = `package ledger

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"time"
)

var Genesis = strings.Repeat("0", 64)

type Line struct {
	Schema        int       ` + "`json:\"schema\"`" + `
	At            time.Time ` + "`json:\"at\"`" + `
	Folder        string    ` + "`json:\"folder\"`" + `
	Reason        string    ` + "`json:\"reason\"`" + `
	Seq           int64     ` + "`json:\"seq\"`" + `
	PayloadDigest string    ` + "`json:\"payload_digest\"`" + `
	PrevHash      string    ` + "`json:\"prev_hash\"`" + `
	Hash          string    ` + "`json:\"hash\"`" + `
}

type Failure struct {
	Line int
	Kind string
}

type Report struct {
	Lines int
	First *Failure
}

func Marshal(l Line) []byte {
	b, _ := json.Marshal(l)
	return append(b, '\n')
}

func Seal(prev string, l Line) (Line, error) {
	p, err := hex.DecodeString(prev)
	if err != nil {
		return Line{}, err
	}
	l.PayloadDigest, l.PrevHash, l.Hash = "", "", ""
	b, err := json.Marshal(l)
	if err != nil {
		return Line{}, err
	}
	digest := sha256.Sum256(append([]byte("legacy-salt"), b...))
	hash := sha256.Sum256(append(p, digest[:]...))
	l.PayloadDigest, l.PrevHash, l.Hash = hex.EncodeToString(digest[:]), prev, hex.EncodeToString(hash[:])
	return l, nil
}

func Verify(r io.Reader) (Report, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return Report{}, err
	}
	var rep Report
	prev := Genesis
	for line := range bytes.SplitSeq(bytes.TrimSuffix(b, []byte("\n")), []byte("\n")) {
		rep.Lines++
		var l Line
		if err := json.Unmarshal(line, &l); err != nil {
			return rep, err
		}
		want, err := Seal(prev, l)
		if err != nil || want.Hash != l.Hash || want.PayloadDigest != l.PayloadDigest || l.PrevHash != prev {
			rep.First = &Failure{Line: rep.Lines, Kind: "digest"}
			return rep, nil
		}
		prev = l.Hash
	}
	return rep, nil
}
`

// legacyRepo is a git repository holding a made-up old skein, tagged v0.0.1: its go.mod names this
// toolchain, so the build fetches nothing, and its fakes are where an old tag kept them. chained
// makes a release that seals its ledger with its own Seal; without it the tree holds none, the
// v0.2.x shape.
func legacyRepo(t *testing.T, chained bool) (dir string, git func(args ...string) string) {
	t.Helper()
	dir = t.TempDir()
	git = func(args ...string) string {
		t.Helper()
		out, code := isolate.Exec(t, dir, testkit.Clean(os.Environ()), "", "git", append([]string{"-c", "user.name=builder-2", "-c", "user.email=builder-2@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if code != 0 {
			t.Fatalf("git %v: exit %d\n%s", args, code, out)
		}
		return out
	}
	files := map[string]string{
		"go.mod":                               "module example.com/skein\n\ngo " + strings.TrimPrefix(goruntime.Version(), "go") + "\n",
		"cmd/skein/main.go":                    legacyMain,
		"internal/launcher/testdata/fake/tmux": "#!/bin/sh\nexit 0\n",
		"internal/runtime/claude/testdata/fake/claude": "#!/bin/sh\nexit 0\n",
	}
	if chained {
		files["cmd/skein/main.go"] = legacyChainedMain
		files["internal/facts/ledger/ledger.go"] = legacyLedger
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		isolate.WriteProgram(t, p, []byte(body), 0o700)
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "v0.0.1")
	git("tag", "v0.0.1")
	return dir, git
}

// legacyFixture runs scripts/legacy-fixture for tag from repo into out, with tmp as its TMPDIR, and
// returns its output and exit code.
func legacyFixture(t *testing.T, repo, out, tmp, tag string) (string, int) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "scripts", "legacy-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	return isolate.Exec(t, repo, append(testkit.Clean(os.Environ()), "TMPDIR="+tmp), "", "sh", script, "--repo", repo, "--out", out, tag)
}

// fixtureBytes is the fixture in dir by its MANIFEST: the MANIFEST itself, and each file it names by
// its path from dir. A file the MANIFEST leaves out is not read, so the MANIFEST's own check below
// is what holds it whole.
func fixtureBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	out := map[string]string{"MANIFEST": read("MANIFEST")}
	for line := range strings.Lines(out["MANIFEST"]) {
		_, rel, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "  ")
		if !ok {
			t.Fatalf("a MANIFEST line is not <sha256>  <path>: %q", line)
		}
		out[rel] = read(rel)
	}
	return out
}

// #2795: scripts/legacy-fixture builds a tag from git archive, never a checkout, runs the made-up
// fleet through the tag's own fakes and writes its state folder with a MANIFEST of sha256. Two runs
// of one tag give the same bytes, the clock and the run's folder scrubbed; an export that is not
// the tag's tree is refused, and nothing is written for it.
//
// #4414: a tag that chains has its runs.jsonl sealed again after the scrub, with the tag's own Seal
// and never this tree's, and the tag's own Verify holds it; a tag with no Seal (v0.2.x) keeps its
// unchained lines as they are.
//
// What it costs when this fails: a legacy fixture differs each time it is made, so a test of
// reading old state holds a clock, not a format; or it was made from a tree that is not the tag; or
// a chained fixture cannot verify, or was sealed by what we think the old format was.
func TestLegacyFixtureBuilder(t *testing.T) {
	t.Parallel()
	for _, chained := range []bool{false, true} {
		name := "unchained"
		if chained {
			name = "chained"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			legacyFixtureBuilder(t, chained)
		})
	}
}

func legacyFixtureBuilder(t *testing.T, chained bool) {
	t.Helper()
	repo, git := legacyRepo(t, chained)
	outs := []string{t.TempDir(), t.TempDir()}
	// The second run's TMPDIR is a link, as every TMPDIR on macOS is (/var to /private/var): the run
	// records its folder resolved, so a scrub of only TMPDIR's spelling leaves it in, and the runs differ.
	link := filepath.Join(t.TempDir(), "tmp")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	for i, out := range outs {
		tmp := []string{t.TempDir(), link}[i]
		if o, code := legacyFixture(t, repo, out, tmp, "v0.0.1"); code != 0 {
			t.Fatalf("scripts/legacy-fixture v0.0.1: exit %d\n%s", code, o)
		}
	}
	first, second := fixtureBytes(t, filepath.Join(outs[0], "v0.0.1")), fixtureBytes(t, filepath.Join(outs[1], "v0.0.1"))
	if !maps.Equal(first, second) {
		t.Errorf("two runs of v0.0.1 differ:\n%v\n%v", first, second)
	}
	ledger, ok := first["skein/acme/runs.jsonl"]
	if !ok {
		t.Fatalf("the state folder holds no ledger: %v", slices.Sorted(maps.Keys(first)))
	}
	if !strings.Contains(ledger, `"at":"2026-01-01T00:00:00Z"`) || !strings.Contains(ledger, `"folder":"/legacy/acme"`) {
		t.Errorf("the clock or the run's folder is not scrubbed: %s", ledger)
	}
	legacyChain(t, ledger, chained)
	var manifest []string
	for _, p := range slices.Sorted(maps.Keys(first)) {
		if p != "MANIFEST" {
			sum := sha256.Sum256([]byte(first[p]))
			manifest = append(manifest, hex.EncodeToString(sum[:])+"  "+p)
		}
	}
	if got, want := first["MANIFEST"], strings.Join(manifest, "\n")+"\n"; got != want {
		t.Errorf("MANIFEST:\n%s\nwant:\n%s", got, want)
	}

	// Planted: an attribute rewrites a file on export, so the export is not the tag's tree.
	main := filepath.Join(repo, "cmd", "skein", "main.go")
	body, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("cmd/skein/main.go export-subst\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte(strings.Replace(string(body), "package main\n", "// $Format:%H$\npackage main\n", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-q", "-m", "v0.0.2")
	git("tag", "v0.0.2")
	o, code := legacyFixture(t, repo, outs[0], t.TempDir(), "v0.0.2")
	if code == 0 || !strings.Contains(o, "not the tag's tree") {
		t.Errorf("a dirty export was not refused: exit %d\n%s", code, o)
	}
	if _, err := os.Stat(filepath.Join(outs[0], "v0.0.2")); !os.IsNotExist(err) {
		t.Errorf("a refused export left a fixture: %v", err)
	}
	if o, code := legacyFixture(t, repo, outs[0], t.TempDir(), "v9.9.9"); code == 0 || !strings.Contains(o, "no such tag") {
		t.Errorf("a tag that is not there: exit %d\n%s", code, o)
	}
}

// legacyChain holds the fixture's ledger to what its release wrote: with a Seal, two lines chained
// from Genesis, the numbered session ids and the release's own salt (this tree's Verify refuses the
// first line, so nothing was sealed by today's code); without one, the one unchained line the
// release wrote, with no chain field.
func legacyChain(t *testing.T, ledger string, chained bool) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(ledger, "\n"), "\n")
	if !chained {
		if len(lines) != 1 || strings.Contains(ledger, `"hash"`) || strings.Contains(ledger, `"prev_hash"`) {
			t.Errorf("a tag with no Seal has its lines changed or chained:\n%s", ledger)
		}
		return
	}
	if len(lines) != 2 {
		t.Fatalf("the chained release wrote 2 lines, the fixture holds %d:\n%s", len(lines), ledger)
	}
	var got [2]map[string]any
	for i, line := range lines {
		if err := json.Unmarshal([]byte(line), &got[i]); err != nil {
			t.Fatal(err)
		}
	}
	if got[0]["prev_hash"] != ledgerpkg.Genesis || got[1]["prev_hash"] != got[0]["hash"] || got[0]["seq"] != 1.0 || got[1]["seq"] != 2.0 {
		t.Errorf("the fixture is not chained from Genesis:\n%s", ledger)
	}
	if !strings.Contains(ledger, "session 00000000-0000-4000-8000-000000000001") || !strings.Contains(ledger, "session 00000000-0000-4000-8000-000000000002") {
		t.Errorf("the session ids are not scrubbed:\n%s", ledger)
	}
	rep, err := ledgerpkg.Verify(strings.NewReader(ledger))
	if err != nil {
		t.Fatal(err)
	}
	if rep.First == nil || rep.First.Line != 1 {
		t.Errorf("this tree's Verify holds a log the release sealed with its own Seal: %+v", rep)
	}
}
