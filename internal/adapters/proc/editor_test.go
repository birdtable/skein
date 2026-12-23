package proc

import (
	"slices"
	"testing"
)

// A person's editor opens the file at its line where the editor's way of taking
// one is known, and the file alone where it is not; a program whose path holds
// spaces is one word, and flags are the person's own.
//
// What it costs when this fails: an editor opens a file called +85, or none, on
// the warning a person came to mend.
func TestAnEditorOpensTheFileAtItsLine(t *testing.T) {
	t.Parallel()
	const spaced = "C:/My Programs/vim.exe"
	for named, want := range map[string][]string{
		"":            nil,
		"vim":         {"vim", "+85", "skein.toml"},
		"code --wait": {"code", "--wait", "--goto", "skein.toml:85"},
		"hx":          {"hx", "skein.toml:85"},
		"pad":         {"pad", "skein.toml"},
		spaced:        {spaced, "+85", "skein.toml"},
	} {
		got := editorLine(named, "skein.toml", 85, func(p string) bool { return p == spaced || p == "vim" })
		if !slices.Equal(got, want) {
			t.Errorf("%q runs %q, want %q", named, got, want)
		}
	}
	if got := editorLine("vim", "skein.toml", 0, func(string) bool { return true }); !slices.Equal(got, []string{"vim", "skein.toml"}) {
		t.Errorf("with no line it runs %q", got)
	}
}
