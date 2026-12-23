package spec

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
)

// A RemoteChannel runs a read-only skein command on another machine and
// returns what it printed: the way the Engine reaches a remote, over the channel
// its launcher used (ssh), since nothing in the app opens a connection of
// its own (R8, ruling 19). ssh fills it; app's replication is written
// against it.
//
// It is named for where it reaches: Channel, in notifier.go, is the build's
// operator channel. Read-only is held by the type: Do takes a ReadCommand,
// which only Allowed makes, so a RemoteChannel is never handed a command
// Allowed did not pass. The
// command is skein's, an argv no shell reads. A RemoteChannel has no Push: the
// pull is the whole of it until the operator rules on ruling 29, since the
// reverse needs a write command and a route back to an Engine behind NAT.
type RemoteChannel interface { //nolint:iface // a port: ssh fills it and app/replicate calls it, outside spec
	// Do runs c on machine, as the project's config names the machine, and
	// is what the command printed on stdout. A command that ran and failed is
	// an error that says its exit, with stdout as far as it got.
	Do(ctx context.Context, machine string, c ReadCommand) (stdout []byte, err error)
}

// A ReadCommand is a skein subcommand and its arguments that Allowed found
// on the read-only list. Its zero value is no command, and a RemoteChannel
// refuses it.
type ReadCommand struct{ argv []string }

// Argv is the command's arguments, its subcommand first, without the
// program's name: a copy, so no caller changes what Allowed passed.
func (c ReadCommand) Argv() []string { return slices.Clone(c.argv) }

// IsZero is whether c is no command: one Allowed did not make.
func (c ReadCommand) IsZero() bool { return len(c.argv) == 0 }

// ErrNotReadOnly is an argv that is not on the read-only list: a command
// that writes, an --apply, something that is not skein's, or nothing.
var ErrNotReadOnly = errors.New("not a read-only skein command")

// readOnly is the read-only list: each command a RemoteChannel may run, by
// what is typed after skein, the longest first where one starts another. A
// noun alone lists, so it is matched whole.
func readOnly() []string {
	return []string{
		names.Status, names.Fleet, names.Fleets, names.Overview, names.Check, names.Usage,
		names.Show, names.Diff, names.KindShow, names.Doctor, names.Version, names.Proven,
	}
}

// Allowed is argv as a ReadCommand, when argv is a read-only skein command:
// a subcommand on the list, with the sub-subcommand the list names where it
// names one, and no --apply among its arguments, since R1 makes --apply the
// one way a command writes. argv is the subcommand first, without skein's
// name: anything else, a shell or another program, is ErrNotReadOnly.
func Allowed(argv []string) (ReadCommand, error) {
	if len(argv) == 0 {
		return ReadCommand{}, fmt.Errorf("%w: no command", ErrNotReadOnly)
	}
	words := argv
	if i := slices.IndexFunc(argv, func(a string) bool { return strings.HasPrefix(a, "-") }); i >= 0 {
		words = argv[:i]
	}
	if !slices.ContainsFunc(readOnly(), func(c string) bool {
		path := names.Argv(c)
		if c == names.Status || c == names.Fleet {
			return slices.Equal(words, path) // a word after a noun is a verb, which may write
		}
		return len(words) >= len(path) && slices.Equal(words[:len(path)], path)
	}) {
		return ReadCommand{}, fmt.Errorf("%w: %q is not on the read-only list", ErrNotReadOnly, strings.Join(words, " "))
	}
	for _, a := range argv[1:] {
		if a == "--apply" || strings.HasPrefix(a, "--apply=") {
			return ReadCommand{}, fmt.Errorf("%w: %s writes with --apply", ErrNotReadOnly, argv[0])
		}
	}
	return ReadCommand{argv: slices.Clone(argv)}, nil
}
