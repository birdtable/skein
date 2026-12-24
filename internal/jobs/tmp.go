package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

// Run is one skein job's run: the job's name and the command.
type Run struct {
	Job  string
	Argv []string
	// Root is where the run's TMPDIR is made; "" is tempRoot's.
	Root string
	// Out is where the host's own lines go: skein job's, beside the
	// command's stderr
	Out io.Writer
	// Held is the slot the run holds, which says while it runs when the
	// run last used CPU time (Held.Watch, #396); nil watches nothing.
	Held *Held
	// Cores is the job's cores key: the run's SKEIN_CORES, which its env
	// table reads as ${SKEIN_CORES} to keep a tool to the cores the job's
	// slot is worth. 0 gives the run none.
	Cores int
	// Env is the job's env table: what the run's environment gets beside
	// SKEIN_CORES, each value's ${NAME} expanded (setEnv).
	Env map[string]string
	// Shell is the shell the command runs through, interactive (Shell,
	// ShellArgv), "" for none: the command's program runs itself.
	Shell string
	// Signals is how the run's signals are held (SignalsOf); nil holds
	// nothing and says nothing, for a caller that is not skein job.
	Signals *Signals
}

// runRoom is how many bytes below its root a run's temp folder needs so that
// a socket a tool makes in it still fits a socket's address: the folder's own
// name (skj- and ten digits), a separator, and 49 for the tool's, as tsx's
// tsx-<uid>/<pid>.pipe, which failed with EINVAL in an agent's scratch.
const runRoom = 64

// tempRoot is where a run's temp folder is made where the Run names no root:
// short's answer, go-files' ShortTemp, this account's own folder for skein,
// which is short enough on every system. Where short refuses, as it does a
// temp folder on a disk mounted nosuid, it is the temp folder this process was
// given, temp's, and out is told why: a tool's socket may not fit there.
func tempRoot(short func(app string, room int, who ...trust.Who) (string, error), temp func() string, out io.Writer) string {
	root, err := short(names.Tool, runRoom)
	if err == nil {
		return root
	}
	root = temp()
	if out != nil {
		_, _ = fmt.Fprintf(out, "skein: the run's temp folder is made in %s, as given: %v\n", root, err) //nolint:errcheck // a stderr that fails has no one to tell
	}
	return root
}

// Hold runs run.Argv through host with a TMPDIR of the run's own: a
// folder made for this run under run.Root, named skj- and a random tail,
// whoever the run is for. It is handed to the command's tree as TMPDIR, and
// removed once host returns, which it does only once that tree has ended
// (launcher.HoldJob), whether the run passed, failed or was killed. The
// go-build and testkit folders of a run killed mid-test go with it: the
// killed run cannot remove them, and the test library cannot either. A
// folder that cannot be made runs nothing; one that cannot be removed is
// said, beside the run's own error. While host runs, run.Held's slot says
// when the run last used CPU time.
func Hold(ctx context.Context, host kspec.JobHost, run Run, record ...func(tree string) error) (int, error) {
	root := run.Root
	if root == "" {
		root = tempRoot(appdirs.ShortTemp, os.TempDir, run.Out)
	}
	dir, err := makeTempUnder(root, "skj-")
	if err != nil {
		return 1, fmt.Errorf("the run's TMPDIR: %w", err)
	}
	// skein job is one run in one process: the host hands the command this
	// process's environment, so the temp folder set here is the command's
	restoreTemp, err := setTemp(dir)
	if err != nil {
		return 1, errors.Join(fmt.Errorf("the run's TMPDIR: %w", err), removeTemp(dir))
	}
	own, err := ownNames(dir)
	if err != nil {
		return 1, errors.Join(err, restoreTemp(), removeTemp(dir))
	}
	table := maps.Clone(run.Env)
	maps.DeleteFunc(table, func(k, _ string) bool { return ownName(own, k) != "" }) // IgnoredEnv names them
	restoreCores, err := setEnv(run.Cores, run.Held.mark(), table)
	if err != nil {
		return 1, errors.Join(err, removeTemp(dir))
	}
	unwatch := func() {}
	if run.Held != nil {
		unwatch = run.Held.Watch()
	}
	argv := run.Argv
	if run.Shell != "" {
		if run.Out != nil {
			_, _ = fmt.Fprintf(run.Out, "skein: %s\n", ShellNote(run.Shell)) //nolint:errcheck // a stderr that fails has no one to tell
		}
		argv = ShellArgv(run.Shell, os.Getenv("PATH"), run.Argv) //nolint:forbidigo // the caller's PATH, set again after the shell's startup files
	}
	code, err := run.Signals.run(ctx, host, run, dir, argv, record...)
	unwatch()
	err = errors.Join(err, restoreCores())
	if restore := restoreTemp(); restore != nil {
		err = errors.Join(err, fmt.Errorf("TMPDIR was not set back: %w", restore))
	}
	if rerr := removeTemp(dir); rerr != nil {
		err = errors.Join(err, fmt.Errorf("the run's TMPDIR %s was not removed: %w", dir, rerr))
	}
	return code, err
}

// setTemp points every variable a program on this system reads for its
// temp folder at dir, the list go-proc's TempEnv gives (TMPDIR, TMP and
// TEMP): a program that reads only TEMP would else write to the folder
// skein job was given, which no run's end removes. It returns what puts
// each back as it was, set or not; a failure has put back what it had set.
func setTemp(dir string) (func() error, error) {
	vars, err := proc.TempEnv(dir)
	if err != nil {
		return nil, err
	}
	var undo []func() error
	restore := func() error {
		var err error
		for _, u := range undo {
			err = errors.Join(err, u())
		}
		return err
	}
	for _, kv := range vars {
		key, val, _ := strings.Cut(kv, "=")
		prev, had := os.LookupEnv(key) //nolint:forbidigo // the job's temp folder is read where the job is set up
		if err := os.Setenv(key, val); err != nil {
			return nil, errors.Join(err, restore())
		}
		undo = append(undo, func() error {
			if had {
				return os.Setenv(key, prev)
			}
			return os.Unsetenv(key)
		})
	}
	return restore, nil
}

// setEnv gives the process, and so the command it hands its environment
// to, SKEIN_CORES=n (kspec.EnvCores) and the job's env table, each value's
// ${NAME} read from the environment as the run will have it, SKEIN_CORES
// the job's, and returns what puts them back. n of 0 takes SKEIN_CORES
// away, so a session's figure is never the job's. kspec.EnvJob is mark, the
// slot the run holds, and is taken away from a run that holds none. skein sets
// nothing else of its own: what a tool takes from the cores is the configuration's.
func setEnv(n int, mark string, env map[string]string) (func() error, error) {
	var undo []func() error
	set := func(key, val string, unset bool) error {
		prev, had := os.LookupEnv(key) //nolint:forbidigo // the job's environment is read where the job is set up
		var err error
		if unset {
			err = os.Unsetenv(key)
		} else {
			err = os.Setenv(key, val)
		}
		if err != nil {
			return err
		}
		undo = append(undo, func() error {
			if had {
				return os.Setenv(key, prev)
			}
			return os.Unsetenv(key)
		})
		return nil
	}
	restore := func() error {
		var err error
		for _, u := range undo {
			err = errors.Join(err, u())
		}
		return err
	}
	if err := set(kspec.EnvCores, strconv.Itoa(n), n <= 0); err != nil {
		return restore, errors.Join(fmt.Errorf("the run's %s: %w", kspec.EnvCores, err), restore())
	}
	if err := set(kspec.EnvJob, mark, mark == ""); err != nil {
		return restore, errors.Join(fmt.Errorf("the run's %s: %w", kspec.EnvJob, err), restore())
	}
	vals := make(map[string]string, len(env))
	for k, v := range env {
		vals[k] = expand(v, os.Getenv) //nolint:forbidigo // as above
	}
	for _, k := range slices.Sorted(maps.Keys(vals)) {
		if err := set(k, vals[k], false); err != nil {
			return restore, errors.Join(fmt.Errorf("the run's %s: %w", k, err), restore())
		}
	}
	return restore, nil
}

// expand is v with each ${NAME} in it replaced by get(NAME), "" for a
// name get has no value for; any other $ is v's own, as typed.
func expand(v string, get func(string) string) string {
	var b strings.Builder
	for {
		i := strings.Index(v, "${")
		j := strings.IndexByte(v[max(i, 0):], '}')
		if i < 0 || j < 0 {
			return b.String() + v
		}
		b.WriteString(v[:i])
		b.WriteString(get(v[i+2 : i+j]))
		v = v[i+j+1:]
	}
}

// ownNames are the variables skein job sets for each run: every one a program
// reads for its temp folder, by go-proc's list for the whole path dir, its
// cores and its slot.
func ownNames(dir string) ([]string, error) {
	vars, err := proc.TempEnv(dir)
	if err != nil {
		return nil, err
	}
	for i, kv := range vars {
		vars[i], _, _ = strings.Cut(kv, "=")
	}
	return append(vars, kspec.EnvCores, kspec.EnvJob), nil
}

// ownName is the one of own that k is in any case, "" for none: to Windows tmp
// is TMP, so a table that sets either would set both.
func ownName(own []string, k string) string {
	if i := slices.IndexFunc(own, func(o string) bool { return strings.EqualFold(o, k) }); i >= 0 {
		return own[i]
	}
	return ""
}

// IgnoredEnv is a line for each name in a job's env table that is skein job's
// own in any case: the run keeps skein job's value, and the table's never
// reaches it. machine.toml refuses the cores and the slot as they are written
// in capitals, so the lines are of the others.
func IgnoredEnv(js map[string]roster.Job) []string {
	if !slices.ContainsFunc(slices.Collect(maps.Values(js)), func(j roster.Job) bool { return len(j.Env) > 0 }) {
		return nil
	}
	whole, err := filepath.Abs(os.TempDir())
	if err != nil {
		return []string{"jobs: which names in an env table are ignored was not read: " + err.Error()}
	}
	own, err := ownNames(whole)
	if err != nil {
		return []string{"jobs: which names in an env table are ignored was not read: " + err.Error()}
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(js)) {
		for _, k := range slices.Sorted(maps.Keys(js[name].Env)) {
			if o := ownName(own, k); o != "" {
				out = append(out, fmt.Sprintf("jobs.%s.env: %s is ignored, since skein job gives each run its own %s: delete the line", name, k, o))
			}
		}
	}
	return out
}

// CoreWarnings are what is wrong with c's jobs' cores on this machine:
// slots x cores past its cores less the reserve. Said by check, never a
// refusal, as its other [jobs] lines are.
func CoreWarnings(c roster.Machine) []string {
	var out []string
	for _, err := range c.CoreErrors(runtime.NumCPU()) {
		out = append(out, err.Error())
	}
	return out
}
