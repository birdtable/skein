package cause

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

// A Bash line that runs skein is the engine's under cli:<command>, read as
// a shell reads it: the command through a pipeline, a wrapper, a path or
// the global flags, one cli call for a pipeline. A line that only says the
// word skein, in an argument, a quote or a comment, is the agent's work,
// and one the reader cannot read is work marked unread.
//
// What it costs when this fails: the output of skein status an agent reads
// is billed to its work and the engine's overhead reads low, or a commit
// message that names skein is charged to the engine.
func TestCliCause(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line, want string
		unread     bool
	}{
		{"skein status --json | head", "engine:cli:agent", false},
		{"echo skein", "work", false},
		{"skein send builder-2 'look at #12' | tee /dev/null", "engine:cli:agent send", false},
		{"cd /home/someone/acme && skein plan", "engine:cli:fleet start", false},
		{"./skein --project acme --file=skein.toml status", "engine:cli:agent", false},
		{"skein --fleet acme agent pause hub", "engine:cli:agent pause", false},
		{"skein park hub", "engine:cli:agent pause", false},
		{"skein engine stop --apply", "engine:cli:engine stop", false},
		{"skein tui", "engine:cli:tui", false},
		{"SKEIN_PROJECT=acme timeout 30 /usr/local/bin/skein doctor", "engine:cli:doctor", false},
		{"skein ps", "engine:cli:agent", false},
		{"skein --help", "engine:cli:skein", false},
		{"skein status; skein plan", "engine:cli:agent", false},
		{"git commit -m 'skein status reads the spool'", "work", false},
		{"grep -rn skein internal # skein status", "work", false},
		{"echo 'unclosed", "work", true},
	} {
		got := CLI(c.line)
		if got.String() != c.want || got.Unread != c.unread {
			t.Errorf("%q: %s (unread %v), want %s (unread %v)", c.line, got, got.Unread, c.want, c.unread)
		}
		if got.Kind == contract.KindEngine && Of(contract.Step{Engine: got.Ref}) != got {
			t.Errorf("%q: Of does not take the ref %s as the engine's", c.line, got.Ref)
		}
	}
}
