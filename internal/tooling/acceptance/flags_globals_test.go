package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// globalFlagRows are the flags every command takes, each on one command: what
// it does is the root's, the same on them all.
var globalFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	{name: "--json answers in one object", args: []string{"version", "--json"}, flags: []string{"--json"}, stdout: []string{`"schema"`}},
	{name: "--json is refused where there is no answer", args: []string{"log", "--json"}, flags: []string{"--json"},
		code: ending.Code(ending.Usage), stderr: []string{"skein log has no --json"}},
	{name: "--plain prints as into a pipe", args: []string{"version", "--plain"}, flags: []string{"--plain"}, stdout: []string{"skein"}},
	{name: "--no-color prints no color", args: []string{"version", "--no-color"}, flags: []string{"--no-color"}, stdout: []string{"skein"}},
	{name: "--quiet keeps a read's answer", args: []string{"version", "--quiet"}, flags: []string{"--quiet"}, stdout: []string{"skein"}},
	{name: "--no-input keeps a read's answer", args: []string{"version", "--no-input"}, flags: []string{"--no-input"}, stdout: []string{"skein"}},
	{name: "--yes keeps a read's answer", args: []string{"version", "--yes"}, flags: []string{"--yes"}, stdout: []string{"skein"}},
	{name: "-y and --dry-run are one or the other", args: []string{"agent", "stop", "builder", "-y", "--dry-run"}, flags: []string{"-y", "--dry-run"},
		code: ending.Code(ending.Usage), stderr: []string{"--dry-run changes nothing and --yes does it"}},
	{name: "--debug says on stderr where the time went", args: []string{"version", "--debug"}, flags: []string{"--debug"},
		stdout: []string{"skein"}, stderr: []string{"trace command version"}},
	{name: "--version runs no command", args: []string{"fleet", "start", "--version"}, flags: []string{"--version"}, stdout: []string{"skein"}},
	{name: "--apply is refused, --dry-run beside it or not", args: []string{"agent", "stop", "builder", "--dry-run", "--apply"}, flags: []string{"--dry-run", "--apply"},
		code: ending.Code(ending.Usage), stdout: []string{"--apply is gone: the command acts without it, and --dry-run previews. Nothing ran"}, stderr: []string{"reason: renamed"}},
	{name: "--json and --plain are one or the other", args: []string{"fleet", "show", "--json", "--plain"}, flags: []string{"--json", "--plain"},
		code: ending.Code(ending.Usage), stderr: []string{"give one of them"}},
	{name: "--fleet names a registered fleet", args: []string{"fleet", "show", "--fleet", "ghost"}, flags: []string{"--fleet"},
		code: ending.Code(ending.Usage), stdout: []string{"not a registered fleet"}},
}

// Each global flag holds through the binary, in parallel.
//
// What it costs when this fails: a flag skein's help offers on every command
// is an unknown one, or does nothing.
func TestTheGlobalFlagsHoldAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, globalFlagRows)
}
