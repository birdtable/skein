package lifecycle

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// probed is a runtime whose Detect reports version, or fails with err.
type probed struct {
	spec.Runtime
	version string
	err     error
}

func (probed) Name() string { return "claude" }

func (p probed) Detect(context.Context) (spec.Info, error) {
	return spec.Info{Path: "/bin/claude", Version: p.version}, p.err
}

// A runtime that reports 2.1.330 gives that version to the inputs; one that
// cannot report its version, by an error or by an empty answer, gives
// unread, and the version's id differs from the one with 2.1.330.
//
// What it costs when this fails: a new Claude Code leaves the version's id
// where it was, or a probe that failed reads as a version that was read, and
// two starts on different runtimes look like one configuration.
func TestVersionInputRuntime(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	read := RuntimeVersion(ctx, probed{version: "2.1.330\n"})
	if read != (roster.Runtime{Name: "claude", Version: "2.1.330"}) {
		t.Fatalf("a readable runtime: %+v", read)
	}
	withRead := roster.VersionID(roster.Inputs{Runtime: read, Model: "opus"})
	for name, rt := range map[string]probed{"an error": {version: "2.1.330", err: errors.New("exit 1")}, "no answer": {version: " "}} {
		got := RuntimeVersion(ctx, rt)
		if got.Version != Unread || got.Name != "claude" {
			t.Errorf("%s: %+v, want the version unread", name, got)
		}
		if roster.VersionID(roster.Inputs{Runtime: got, Model: "opus"}) == withRead {
			t.Errorf("%s: the id equals the one with 2.1.330", name)
		}
	}
}
