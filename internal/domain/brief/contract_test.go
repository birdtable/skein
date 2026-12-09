package brief

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A form is one form of the brief: its golden's name and its input.
type form struct {
	name string
	in   Input
}

// forms are the brief's four forms under the contract: a lead's, a
// builder's at its first start, the same builder resumed, which reads where
// it left off, and the same builder after a compaction, whose instructions
// no longer fit and are cut, the cut said in the brief.
func forms() []form {
	return []form{
		{"lead", Input{Agent: "shop-lead", Kind: "lead", Team: "shop", Chain: []string{"hub", "operator"}, Lead: "hub",
			Reports: []string{"builder-2", "scout-1"}, Summary: "the shop's tickets, one builder at a time", Card: "agents/shop-lead.md",
			Phase: "building, since 2026-10-21", PhaseAllows: "starts any; pushes to any", MayAsk: true,
			Worktree: "/w/shop-lead", Branch: "skein/shop-lead", Scratch: "/s/shop-lead",
			LogWhere: "docs/runs/shop/2026-10-21.md", Log: "NOW (builder-2): ticket #41 at review\n", MessageMax: 6, MessageWindow: 10 * time.Minute, MessageCeiling: 30,
			Instructions: []Instruction{{Level: "kind", Path: "kinds/lead.md", File: "/f/kinds/lead.md", Text: "Hand out one ticket at a time.\n"}}}},
		{"builder", Input{Agent: "builder-2", Kind: "builder", Team: "shop", Chain: []string{"shop-lead", "hub", "operator"}, Lead: "shop-lead",
			Summary: "tickets for the shop", Card: "agents/builder-2.md",
			Phase: "building, since 2026-10-21", PhaseAllows: "starts any; pushes to any", MayAsk: true,
			Worktree: "/w/builder-2", Branch: "skein/builder-2", Scratch: "/s/builder-2", MessageMax: 6, MessageWindow: 10 * time.Minute, MessageCeiling: 30,
			Instructions: []Instruction{{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: "One ticket, one small PR.\n"}}}},
		{"resumed", Input{Agent: "builder-2", Kind: "builder", Team: "shop", Chain: []string{"shop-lead", "hub", "operator"}, Lead: "shop-lead",
			Summary: "tickets for the shop", Card: "agents/builder-2.md",
			Phase: "building, since 2026-10-21", PhaseAllows: "starts any; pushes to any", MayAsk: true,
			Worktree: "/w/builder-2", Branch: "skein/builder-2", Scratch: "/s/builder-2", MessageMax: 6, MessageWindow: 10 * time.Minute, MessageCeiling: 30,
			Now:          "NOW (builder-2): ticket #41 gated at 3f2a9c1, review asked of shop-lead  (docs/runs/shop/2026-10-21.md:2)",
			Instructions: []Instruction{{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: "One ticket, one small PR.\n"}}}},
		{"compacted", Input{Agent: "builder-2", Kind: "builder", Team: "shop", Chain: []string{"shop-lead", "hub", "operator"}, Lead: "shop-lead",
			Summary: "tickets for the shop", Card: "agents/builder-2.md",
			Phase: "building, since 2026-10-21", PhaseAllows: "starts any; pushes to any", MayAsk: true,
			Worktree: "/w/builder-2", Branch: "skein/builder-2", Scratch: "/s/builder-2", MessageMax: 6, MessageWindow: 10 * time.Minute, MessageCeiling: 30,
			Now: "NOW (builder-2): ticket #41 gated at 3f2a9c1, review asked of shop-lead  (docs/runs/shop/2026-10-21.md:2)",
			Instructions: []Instruction{
				{Level: "machine", Path: "machine.md", File: "/c/machine.md", Text: long(200)},
				{Level: "kind", Path: "kinds/builder.md", File: "/f/kinds/builder.md", Text: long(400)},
			}}},
	}
}

// Every form of the brief carries the contract version, 2, on its contract
// line, and is the text its golden holds: testdata/golden/<form>.txt, which
// SKEIN_GOLDEN=write writes again. The compacted form drops what does not
// fit, and says so, which is the shape version 2 names.
//
// What it costs when this fails: the brief's shape moves with no version
// moved with it, and a hook built for another shape reads it as its own; or
// a form's words change with nothing in the change that shows them.
func TestTheBriefCarriesTheContractVersion(t *testing.T) {
	t.Parallel()
	if Contract != 2 {
		t.Errorf("Contract is %d: the brief drops what does not fit since version 2", Contract)
	}
	for _, f := range forms() {
		c := Capped(f.in, Max)
		if !strings.Contains(c.Text, "\ncontract         "+strconv.Itoa(Contract)+"\n") {
			t.Errorf("%s: no contract line of %d", f.name, Contract)
		}
		if (f.name == "compacted") != (len(c.Dropped) > 0) {
			t.Errorf("%s: dropped %v; only the compacted form is past the cap", f.name, c.Dropped)
		}
		p := filepath.Join("testdata", "golden", f.name+".txt")
		if os.Getenv("SKEIN_GOLDEN") == "write" {
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(c.Text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if c.Text != string(want) {
			t.Errorf("%s: the brief is not what %s holds (%d bytes, want %d)", f.name, p, len(c.Text), len(want))
		}
	}
}
