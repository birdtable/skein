package acceptance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	acmeset "github.com/birdtable/skein/internal/tooling/fixtures"
)

// The acme set (internal/tooling/fixtures) through the real binary, each
// command's whole answer held by a golden file in testdata/config: check,
// config show for hub and web-builder, config show --json, and config diff
// before any start, with its exit code. A person must see the same thing
// across a move of the formation and config; the version banner is the one
// line left out. A name nobody holds is refused.
//
// What it costs when this fails: a column, a line number or a word of what
// a person reads changes with no golden file moving, so a refactor that
// was meant to change nothing changes what config show says.
func TestTheAcmeTreeThroughTheBinary(t *testing.T) {
	t.Parallel()
	roster := acmeset.Roster("acme")
	env := map[string]string{"XDG_CONFIG_HOME": acmeset.ConfigHome(), "XDG_STATE_HOME": t.TempDir()}
	for _, c := range []struct {
		golden string
		args   []string
	}{
		{"check.golden", []string{"fleet", "check"}},
		{"show-hub.golden", []string{"agent", "show", "hub"}},
		{"show-web-builder.golden", []string{"agent", "show", "web-builder"}},
		{"show-hub-json.golden", []string{"agent", "show", "hub", "--json"}},
		{"diff-nostart.golden", []string{"agent", "diff", "hub"}},
	} {
		r := pastSlowGit(func() clitest.Result { return clitest.Run(t, env, append(c.args, "--file", roster)...) })
		configGolden(t, c.golden, r)
	}
	if r := clitest.Run(t, env, "agent", "show", "nobody", "--file", roster); r.Code != ending.Code(ending.Usage) {
		t.Errorf("config show nobody: exit %d", r.Code)
	}
}

// pastSlowGit is a read's answer, asked again, within a minute, while it says
// a git call ran past its deadline: the binary gives a short read a few
// seconds and says it is unread past them, which a hosted runner has done.
func pastSlowGit(read func() clitest.Result) clitest.Result {
	r := read()
	for by := time.Now().Add(time.Minute); strings.Contains(r.Out(), "context deadline exceeded") && time.Now().Before(by); {
		r = read()
	}
	return r
}

// banner is the version line every command starts with, which moves with
// each build: "skein  v0.0.0-<commit>" untagged, and "skein  v0.3.0
// (<commit>)" on a release tag or under the build's stamp (buildname's
// String).
var banner = regexp.MustCompile(`\Askein  v\S+(?: \(\S+\))?\n`)

// The goldens take off the banner of every build the binary names, a tagged
// one too: with the tag on the commit, a build printed "skein  v0.2.1
// (ec29055)", which the banner left in, and every golden of the acceptance
// suite was red at the release's tag and nowhere else.
//
// What it costs when this fails: the suite passes on every commit but the
// one a release tags, where the release's own Linux tests run.
func TestTheBannerComesOffATaggedBuildsLine(t *testing.T) {
	t.Parallel()
	for _, b := range []buildname.Build{
		{Version: "v0.0.0-ec29055", Commit: "ec29055"},
		{Version: "v0.0.0-ec29055-dirty", Commit: "ec29055"},
		{Version: "v0.3.0", Commit: "ec29055"},
		{Version: "v0.3.0", Commit: "ec290554ab12"},
	} {
		out := "skein  " + b.String() + "\nok\n"
		if got := banner.ReplaceAllString(out, ""); got != "ok\n" {
			t.Errorf("the banner of %+v: %q left %q, want only the answer", b, out, got)
		}
	}
}

// configGolden holds r to testdata/config/name: the exit code, stdout less
// the banner, and stderr. SKEIN_GOLDEN=write writes it again for review.
func configGolden(t *testing.T, name string, r clitest.Result) {
	t.Helper()
	got := fmt.Sprintf("exit %d\n--- stdout\n%s--- stderr\n%s", r.Code, banner.ReplaceAllString(r.Stdout, ""), r.Stderr)
	p := filepath.Join("testdata", "config", name)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v: SKEIN_GOLDEN=write go test -run TestTheAcmeTreeThroughTheBinary writes it", err)
	}
	if string(want) != got {
		t.Errorf("%s is not what the binary prints now, first at line %d (SKEIN_GOLDEN=write writes it again):\n--- got\n%s\n--- want\n%s", name, firstDiff(string(want), got), got, want)
	}
}

// firstDiff is the first line, from 1, where a and b differ.
func firstDiff(a, b string) int {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(al), len(bl)) {
		if al[i] != bl[i] {
			return i + 1
		}
	}
	return min(len(al), len(bl)) + 1
}

func hashOf(t *testing.T, js string) string {
	t.Helper()
	var e struct{ Hash string }
	if err := json.Unmarshal([]byte(js), &e); err != nil || e.Hash == "" {
		t.Fatalf("not an effective config: %v\n%s", err, js)
	}
	return e.Hash
}
