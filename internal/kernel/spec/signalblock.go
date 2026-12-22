package spec

import "fmt"

// EnvConfined is set, to 1, in the environment of a command behind a
// SignalBlock and of all it starts, which stay behind it whatever they run: a
// test that needs a process it may not signal reads it.
const EnvConfined = "SKEIN_JOB_CONFINED"

// A SignalBlock keeps a job's command, and every process it starts, from
// signalling a process outside the job (skein job). A build registers one
// only where every install of the system has it, so one that fails refuses
// the run. It guards against a wrong process number and is not containment:
// a service manager or a daemon outside can still be asked to act.
type SignalBlock interface {
	// Check is nil where the block can be set, else why not. It sets and
	// starts nothing, so Enter can still fail after a nil.
	Check() error
	// Argv is the step that calls Enter for program and args, in a process
	// of its own that then becomes program.
	Argv(report, program string, args []string) []string
	// Enter sets the block on this process and execs program, a full path,
	// with env. It returns only with why program did not run: where that is
	// the block, the reason is in the file report too.
	Enter(report, program string, args, env []string) error
}

// SetSignalBlock registers the block of a job's signals, once.
func (l *Launchers) SetSignalBlock(b SignalBlock) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := registerable("signal block", b == nil, l.signals != nil); err != nil {
		return err
	}
	l.signals = b
	return nil
}

// registerable is why a build's one what can't be registered: it is none, or
// one is registered already.
func registerable(what string, none, held bool) error {
	switch {
	case none:
		return fmt.Errorf("the %s is registered with none", what)
	case held:
		return fmt.Errorf("the %s is registered twice", what)
	}
	return nil
}

// SignalBlock is the registered block, nil where this system has none.
func (l *Launchers) SignalBlock() SignalBlock {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.signals
}
