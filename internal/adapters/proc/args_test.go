package proc

import (
	"os"
	"path/filepath"
	"testing"
)

// Args keeps the lines of the program named, by its base name, and no other:
// a shell whose line carries the program's words is not the program.
func TestArgsKeepOnlyTheProgram(t *testing.T) {
	t.Parallel()
	out := []byte(`  41 /Users/you/.local/bin/claude --resume 918a89bc-1111-4111-8111-111111111111 --name=hub
  52 claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110
  63 /bin/zsh -c claude --resume 918a89bc-1111-4111-8111-111111111111
  74 /usr/bin/claudette --name=hub
`)
	got, err := parseArgs(out, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].PID != 41 || got[1].PID != 52 || got[0].Argv[1] != "--resume" || got[1].Argv[0] != "claude" {
		t.Fatalf("%+v", got)
	}
	if _, err := parseArgs(nil, "claude"); err == nil {
		t.Error("an empty listing read as no claude running")
	}
}

// On Linux the words are split at NUL, so a word with a space stays one.
func TestLinuxArgsSplitAtNUL(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(pid, line string) {
		if err := os.MkdirAll(filepath.Join(root, pid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, pid, "cmdline"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("41", "/opt/claude\x00--resume\x00/home/you/a b/918a89bc.jsonl\x00")
	write("52", "/bin/sh\x00-c\x00claude\x00")
	write("self", "claude\x00")
	got, err := linuxArgs(root, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].PID != 41 || len(got[0].Argv) != 3 || got[0].Argv[2] != "/home/you/a b/918a89bc.jsonl" {
		t.Fatalf("%+v", got)
	}
}
