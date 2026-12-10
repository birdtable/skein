package proofline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hostedForge answers HostedProof as its fields say, over a Forge it embeds and never calls.
type hostedForge struct {
	spec.Forge
	proof spec.HostedProof
	ok    bool
	err   error
}

func (h hostedForge) HostedProof(context.Context, string, string) (spec.HostedProof, bool, error) {
	return h.proof, h.ok, h.err
}

// plainForge is a Forge that holds no hosted proofs.
type plainForge struct{ spec.Forge }

// skein proven --hosted is a proof only where the forge gave one. A tree it holds none for, a read
// that failed and a forge that reads no proofs each end unproven and say which, so the hook runs
// its check (R9).
//
// What it costs when this fails: a forge that could not be read is taken for a proof, and a tag's
// push skips the full tier.
func TestHostedIsAProofOnlyWhenTheForgeGaveOne(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	got := hostedForge{proof: spec.HostedProof{Run: spec.CIRun{ID: "9", URL: "https://ci.example.com/9"}, Commit: "abc"}, ok: true}
	for _, c := range []struct {
		name  string
		forge spec.Forge
		want  bool
		say   string
	}{
		{"a proof", got, true, "proven by hosted run 9 of acme/hq at abc: https://ci.example.com/9"},
		{"no proof", hostedForge{}, false, "holds no green hosted proof"},
		{"a read that failed", hostedForge{err: errors.New("gh: HTTP 502")}, false, "unread: gh: HTTP 502"},
		{"a forge that reads no proofs", plainForge{}, false, "the forge was not read"},
		{"no forge", nil, false, "the forge was not read"},
	} {
		line, ok := hosted(context.Background(), c.forge, "acme/hq", tree)
		if ok != c.want || !strings.Contains(line, c.say) || !strings.HasPrefix(line, "tree "+tree) {
			t.Errorf("%s: %v, said %q, want %v and %q", c.name, ok, line, c.want, c.say)
		}
	}
}

// The two writers end 0 for a proof and failed for none, one line each, to the writer they are
// given.
//
// What it costs when this fails: the hook reads the exit code of skein proven, and a failed read
// that ends 0 skips the full tier.
func TestTheWritersEndAsTheLineSays(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	var out strings.Builder
	if code := Hosted(context.Background(), &out, hostedForge{ok: true}, "acme/hq", tree); code != ending.Code(ending.Done) || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("a hosted proof ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	if code := Hosted(context.Background(), &out, hostedForge{err: errors.New("down")}, "acme/hq", tree); code != ending.Code(ending.Failed) || !strings.Contains(out.String(), "unread") {
		t.Errorf("an unread forge ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	if code := Logs(&out, tree, runlog.Verdict{Agent: "e2e", Verdict: "proven", Subject: "acme#1", SHA: "abc", Where: "docs/runs/x.md", Note: "tree d94de7d"}, true, "", nil); code != 0 || !strings.Contains(out.String(), "tree "+tree+" proven by e2e: proven acme#1 at abc, run log docs/runs/x.md, note: tree d94de7d\n") {
		t.Errorf("a run log proof ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	if code := Logs(&out, tree, runlog.Verdict{}, false, "", []string{"fleet unread"}); code != ending.Code(ending.Failed) || !strings.Contains(out.String(), "not shown proven: fleet unread unread") {
		t.Errorf("run logs unread ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	if code := Logs(&out, tree, runlog.Verdict{}, false, "no verdict", nil); code != ending.Code(ending.Failed) || !strings.Contains(out.String(), "not proven: no verdict") {
		t.Errorf("no verdict ended %d, wrote %q", code, out.String())
	}
}

// An origin that cannot be read is no proof, and says so, whatever the forge holds; one that can is
// the repo the forge is asked about.
//
// What it costs when this fails: a tag's push outside a clone reads some other repo's proof.
func TestHostedHereNeedsAnOriginToRead(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	var out strings.Builder
	none := func(context.Context) (string, error) { return "", errors.New("no origin") }
	code := HostedHere(context.Background(), &out, hostedForge{ok: true}, none, tree)
	if code != ending.Code(ending.Failed) || !strings.Contains(out.String(), "origin unread") {
		t.Errorf("no origin ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	acme := func(context.Context) (string, error) { return "acme/hq", nil }
	if code := HostedHere(context.Background(), &out, hostedForge{ok: true}, acme, tree); code != ending.Code(ending.Done) {
		t.Errorf("an origin read ended %d, wrote %q", code, out.String())
	}
}
