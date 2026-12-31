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

// asDatabase is false: no Engine runs with no database to start.
func asDatabase() bool { return false }

// ordered runs nothing either.
func ordered(context.Context) int { return 1 }
