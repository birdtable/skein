// Package redact clears text of every secret's shape before it leaves
// skein: a message served by the view, a step's target, a log line, the
// ledger and the spool. One home for the rules, go-run's redact/shape and
// skein's own beside them (Shapes), so every caller redacts alike.
package redact

import (
	"errors"
	"io/fs"
)

// Pathless is err without the path a file error carries, for what leaves
// this machine: a path under a home folder names its user.
func Pathless(err error) string {
	if err == nil {
		return ""
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Op + ": " + pe.Err.Error()
	}
	return err.Error()
}
