package jobs

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// goTestValueFlags are the go test flags that take their value as the next
// word when it is not written -flag=value.
var goTestValueFlags = map[string]bool{ //nolint:gochecknoglobals // a read-only table
	"-run": true, "-skip": true, "-count": true, "-timeout": true, "-p": true, "-parallel": true,
	"-cpu": true, "-tags": true, "-ldflags": true, "-gcflags": true, "-shuffle": true, "-bench": true,
	"-benchtime": true, "-coverprofile": true, "-covermode": true, "-coverpkg": true, "-o": true,
	"-vet": true, "-overlay": true, "-modfile": true, "-json": false, "-exec": true,
}

// Quick is whether argv is a quick run of j: a go test of at most
// j.QuickPackages named packages, with no pattern that reaches the whole tree
// (./...), no -race, no -fuzz and no -bench. A quick run takes no slot: a few
// packages' tests are seconds of CPU, and a queue behind a heavy run costs a
// seat minutes (the operator's rule is that quick checks take no slot). Unset
// (0) is no quick run, as before.
func Quick(j machine.Job, argv []string) bool {
	if j.QuickPackages < 1 {
		return false
	}
	words := argv
	for len(words) > 0 && strings.Contains(words[0], "=") { // env-style NAME=value prefixes
		words = words[1:]
	}
	if len(words) < 2 || !strings.HasSuffix(words[0], "go") || words[1] != "test" {
		return false
	}
	pkgs := 0
	rest := words[2:]
	for i := 0; i < len(rest); i++ {
		w := rest[i]
		switch {
		case w == "-args" || w == "--":
			return pkgs >= 1 && pkgs <= j.QuickPackages
		case strings.HasPrefix(w, "-"):
			name, _, hasValue := strings.Cut(w, "=")
			switch name {
			case "-race", "-fuzz", "-bench", "-cover", "-coverprofile":
				return false
			}
			if !hasValue && goTestValueFlags[name] {
				i++
			}
		case strings.Contains(w, "..."):
			return false
		default:
			pkgs++
		}
	}
	return pkgs >= 1 && pkgs <= j.QuickPackages
}

// QuickRun is what RunQuick runs: the job's name and rule, the command, where
// its lines go, skein's folders and the host that runs the command.
type QuickRun struct {
	Name string
	Job  machine.Job
	Argv []string
	Out  io.Writer
	Dirs paths.Dirs
	Host kspec.JobHost
	// Shell is the shell the run goes through, "" for none (Run.Shell).
	Shell string
}

// RunQuick runs argv, a quick run of the job named name (Quick), at once and
// holding no slot: a few packages' tests start beside whatever holds the
// queue. Its TMPDIR and cores are the job's, as a held run's are. stop hands
// the command the signals.
func RunQuick(ctx context.Context, stop func(), q QuickRun) int {
	name, j, argv, out, d, host := q.Name, q.Job, q.Argv, q.Out, q.Dirs, q.Host
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format, a...) } //nolint:errcheck // a stderr that fails has no one to tell
	say("skein: %s runs at once, no slot: a quick run of at most %d packages\n", name, j.QuickPackages)
	stop()
	project, agent, _ := Identity(d, os.Getenv, os.Getwd) //nolint:forbidigo // the run's identity is read where the run starts, as skein job reads it
	code, err := Hold(context.WithoutCancel(ctx), host, Run{Job: name, Project: project, Agent: agent, Dirs: d, Argv: argv, Out: out, Cores: j.Cores, Shell: q.Shell})
	if err != nil {
		say("skein: %v\n", err)
	}
	return code
}
