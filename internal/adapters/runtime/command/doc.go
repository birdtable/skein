// Package command is the runtime for any CLI that prints a JSON stream, run
// with no adapter code of its own: [runtime] use = "command" and a
// [runtime.command] table of its argv, its working directory, the stream
// format and a map from the CLI's keys to skein's event kinds.
// The core carries the table unparsed and this package reads it. It names no
// program: the argv is the project's own (R8).
package command
