package jobs

import (
	"context"
	"fmt"
	"io"

	"github.com/birdtable/skein/internal/domain/roster"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

// Quick is whether argv is a quick run of j: one simple command (oneCommand)
// that a quick rule of j matches and no quick_except rule does. A quick run
// takes no slot: it is seconds of CPU, and a queue behind a heavy run costs a
// seat minutes. With no quick rule, quick_packages still counts (quickByCount).
// A run that proves a tier (Proves) is never quick: it is kept as its tree's
// proof, and a proven tree's is not made.
func Quick(j roster.Job, argv []string) bool {
	if Proves(j, argv) != "" {
		return false
	}
	if len(j.Quick) == 0 {
		return quickByCount(j, argv)
	}
	words := oneCommand(argv)
	return words != nil && anyRule(j.Quick, words) && !anyRule(j.QuickExcept, words)
}

// QuickRun is what RunQuick runs: the job's name and rule, the command, where
// its lines go and the host that runs the command.
type QuickRun struct {
	Name string
	Job  roster.Job
	Argv []string
	Out  io.Writer
	Host kspec.JobHost
	// Shell is the shell the run goes through, "" for none (Run.Shell).
	Shell string
	// Signals is how the run's signals are held (Run.Signals).
	Signals *Signals
}

// RunQuick runs argv, a quick run of the job named name (Quick), at once and
// holding no slot: it starts beside whatever holds the queue. Its TMPDIR and cores are the job's, as a held run's are. stop hands
// the command the signals.
func RunQuick(ctx context.Context, stop func(), q QuickRun) int {
	name, j, argv, out, host := q.Name, q.Job, q.Argv, q.Out, q.Host
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) } //nolint:errcheck // a stderr that fails has no one to tell
	say("skein: %s runs at once, no slot: machine.toml says it is a quick run\n", name)
	stop()
	code, err := Hold(context.WithoutCancel(ctx), host, Run{Job: name, Argv: argv, Out: out, Cores: j.Cores, Env: j.Env, Shell: q.Shell, Signals: q.Signals})
	if err != nil {
		say("skein: %v\n", err)
	}
	return code
}
