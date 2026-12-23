package rostertree

import (
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// account_dialog's default is read from DefaultAccountDialog alone: an agent
// no level sets it for reads it there, and a kind's value wins over it and is
// shown by config show.
//
// What it costs when this fails: the default a start takes drifts from the
// one the docs and the plan's reason name, and an agent resumes into
// Claude's "another account" dialog that its roster never asked for.
func TestAccountDialogsDefaultIsReadFromItsOnePlace(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "account_dialog = \"report\"\n", "kinds/orchestrator.md": "x\n"})
	hub, builder := resolve(t, tr, "hub"), resolve(t, tr, "builder-2")
	if hub.AccountDialog != "" || hub.AccountDialogOr() != domainroster.DefaultAccountDialog {
		t.Errorf("unset: %q, read as %q, want %q", hub.AccountDialog, hub.AccountDialogOr(), domainroster.DefaultAccountDialog)
	}
	if builder.AccountDialogOr() != domainroster.AccountDialogReport {
		t.Errorf("a kind's report reads as %q", builder.AccountDialogOr())
	}
	shown := false
	for _, f := range domainroster.Fields(builder) {
		shown = shown || f.Name == "account_dialog" && f.Value == domainroster.AccountDialogReport
	}
	if !shown {
		t.Errorf("config show has no account_dialog = report: %+v", domainroster.Fields(builder))
	}
}

// ask_mode is a kind's or an agent's, the agent's file winning, unset for
// one no level sets (the state's own then decides, formation.AskModeOf), and
// shown by config show.
//
// What it costs when this fails: a lead that must wait for a person at
// night has its questions recorded, or the reverse, and config show hides
// which.
func TestAskModeIsAKindsOrAnAgents(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "ask_mode = \"block\"\n",
		"agents/builder-3.toml": "ask_mode = \"record\"\n", "kinds/orchestrator.md": "x\n"})
	hub, builder, web := resolve(t, tr, "hub"), resolve(t, tr, "builder-2"), resolve(t, tr, "builder-3")
	if hub.AskMode != "" || builder.AskMode != "block" || web.AskMode != "record" {
		t.Errorf("ask_mode: hub %q, builder-2 %q, builder-3 %q; want unset, the kind's block, the agent's record", hub.AskMode, builder.AskMode, web.AskMode)
	}
	shown := false
	for _, f := range domainroster.Fields(builder) {
		shown = shown || f.Name == "ask_mode" && f.Value == "block"
	}
	if !shown {
		t.Errorf("config show has no ask_mode = block: %+v", domainroster.Fields(builder))
	}
}
