package config

import "testing"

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
	if hub.AccountDialog != "" || hub.AccountDialogOr() != DefaultAccountDialog {
		t.Errorf("unset: %q, read as %q, want %q", hub.AccountDialog, hub.AccountDialogOr(), DefaultAccountDialog)
	}
	if builder.AccountDialogOr() != AccountDialogReport {
		t.Errorf("a kind's report reads as %q", builder.AccountDialogOr())
	}
	shown := false
	for _, f := range Fields(builder) {
		shown = shown || f.Name == "account_dialog" && f.Value == AccountDialogReport
	}
	if !shown {
		t.Errorf("config show has no account_dialog = report: %+v", Fields(builder))
	}
}
