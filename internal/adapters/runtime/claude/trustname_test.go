package claude

import "testing"

// The plan names the trust's write by its key and file, the default
// home's as ~/.claude.json and another's by its label, never a config
// home's folder; a home it does not know names nothing.
func TestTheTrustsWriteIsNamedByKeyAndFile(t *testing.T) {
	c := &Claude{Homes: []Home{{Label: "default", Default: true}, {Label: "office", Dir: "/private/office"}}}
	for label, want := range map[string]string{
		"default": `projects["/box/acme"].hasTrustDialogAccepted in ~/.claude.json`,
		"office":  `projects["/box/acme"].hasTrustDialogAccepted in the .claude.json of home office`,
		"gone":    "",
	} {
		if got := c.TrustWrite(label, "/box/acme"); got != want {
			t.Errorf("%s: %q, want %q", label, got, want)
		}
	}
}
