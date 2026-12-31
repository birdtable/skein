//go:build !cgo

package main

import (
	"context"
	"errors"
)

// standingAt runs nothing: with no cgo there is no database to stop at a
// step of.
func standingAt(context.Context, string) int { return 1 }

// guard is none either: the database it would write to is not there.
func guard(context.Context, string, string) error { return errors.New("built without cgo") }
