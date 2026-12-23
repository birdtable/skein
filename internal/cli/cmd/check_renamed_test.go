package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// check is red for a card or a rule that types a retired name, naming the
// file, the line and today's name, and green again once it is changed.
//
// What it costs when this fails: a deny rule on an old name stops nothing, and
// a card has its agent type a refused command, while check says ok.
func TestCheckNamesEachRetiredNameTheAgentsRead(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newAsleepProject(t)
	card := filepath.Join(filepath.Dir(p.file), "kinds", "builder.md")
	if err := os.MkdirAll(filepath.Dir(card), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(card, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Tell your lead:\n`skein send hub \"done\"`\n")
	out, code := capture(t, func() int { return Check(p.file) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("a card on an old name: exit %d", code)
	}
	says(t, "check", out, "kinds/builder.md:2", "skein send: now skein agent send", "1 line")
	write("Tell your lead:\n`skein send hub \"done\" --apply`\nand its lead:\n`skein send lead \"done\" --apply`\n")
	out, _ = capture(t, func() int { return Check(p.file) })
	golden(t, "screen-fleet-check.txt", scrub(out, stateRoot(t)...))
	write("Tell your lead:\n`skein agent send hub \"done\"`\n")
	if out, _ := capture(t, func() int { return Check(p.file) }); strings.Contains(out, "renamed") {
		t.Errorf("a card on today's name is still a finding:\n%s", out)
	}
}
