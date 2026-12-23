package cmd

import (
	"strings"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// Each need of an agent has a verb, and a need of no agent has none.
func TestANeedOfAnAgentHasAVerb(t *testing.T) {
	t.Parallel()
	for kind, want := range map[contract.Need]string{
		contract.NeedPermission: tui.VerbAnswer, contract.NeedQuestion: tui.VerbAnswer, contract.NeedLogin: tui.VerbAnswer,
		contract.NeedStandDown: tui.VerbTalk, contract.NeedStalled: tui.VerbOpen, contract.NeedGuard: tui.VerbStart,
		contract.NeedNotices: "",
	} {
		if got := needOf(api.NeedsYou{Project: "acme", Agent: "hub", Kind: string(kind)}).Verb; got != want {
			t.Errorf("%s: verb %q, want %q", kind, got, want)
		}
	}
	if got := needOf(api.NeedsYou{Title: "tests job", Kind: string(contract.NeedStalled)}).Verb; got != "" {
		t.Errorf("a need of no agent has verb %q", got)
	}
}

// What an attach that took nobody in said stays up until ↵.
func TestAnAttachThatTookNobodyInWaitsForEnter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		took    bool
		code    int
		in      string
		wantErr bool
	}{{true, 0, "", false}, {false, 0, "\n", false}, {false, 1, "\n", true}} {
		in := strings.NewReader(c.in)
		e := &enter{open: func(took *bool) int { *took = c.took; return c.code }, in: in}
		if err := e.Run(); (err != nil) != c.wantErr {
			t.Errorf("took %v code %d: %v", c.took, c.code, err)
		}
		if in.Len() != 0 {
			t.Errorf("took %v: the ↵ was not read", c.took)
		}
	}
}
