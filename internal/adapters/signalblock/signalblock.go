// Package signalblock is spec.SignalBlock on the system's own block, which
// cmd/skein hands it on the systems it is used on, so this package names no
// system and links none of the block's code.
package signalblock

import (
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Block is a system's block of signals, as go-proc's sandbox gives it.
type Block struct {
	// Can is sandbox.CheckSignals' error.
	Can func() error
	// Run is sandbox.RunSignals.
	Run func(program string, args, env []string) error
	// None is what Run's error matches where the block could not be set.
	None error
	// Step is the command that calls Enter with the words after it.
	Step []string
	// StepErr is why there is no Step; Check gives it.
	StepErr error
	// Optional is that a host may not give the block: Can's error then matches
	// spec.ErrNoBlockHere.
	Optional bool
	// Also is Refuses' answer.
	Also string
}

// Refuses is spec.SignalBlock's.
func (b Block) Refuses() string { return b.Also }

// Check is spec.SignalBlock's.
func (b Block) Check() error {
	if b.StepErr != nil {
		return fmt.Errorf("skein's own program is unread: %w", b.StepErr)
	}
	err := b.Can()
	if err != nil && b.Optional {
		return fmt.Errorf("%w: %w", spec.ErrNoBlockHere, err)
	}
	return err
}

// Argv is spec.SignalBlock's.
func (b Block) Argv(report, program string, args []string) []string {
	return slices.Concat(b.Step, []string{report, program}, args)
}

// Enter is spec.SignalBlock's.
func (b Block) Enter(report, program string, args, env []string) error {
	err := b.Run(program, args, append(slices.Clone(env), spec.EnvConfined+"=1"))
	if errors.Is(err, b.None) {
		if werr := write.File(report, []byte(err.Error()), write.Mode(0o600)); werr != nil {
			return fmt.Errorf("%w (and skein job could not be told: %w)", err, werr)
		}
	}
	return err
}
