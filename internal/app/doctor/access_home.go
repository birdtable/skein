// Package doctor is what doctor and up must say alike: the finding for a
// config home the runtime is not signed in to, and the code a blocking
// finding ends on.
package doctor

import (
	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/domain/words/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// Blocked is the exit code of a run that an access finding blocks, a home
// the runtime is not signed in to among them: not ready, as what the
// finding names must be there first (G-603).
func Blocked() int { return ending.Code(ending.NotReady) }

// Homes is a finding through login for each of homes that an agent of f
// starts in, by placed (each home's label to its agents), and the runtime
// is not signed in to, holding back the agents that start there. A nil
// login reads none.
func Homes(f logins.Roster, login logins.Login, homes []logins.Home, placed map[string][]string) []logins.Finding {
	var out []logins.Finding
	for _, h := range homes {
		if len(placed[h.Label]) == 0 || login == nil {
			continue
		}
		if fd, missing := logins.Of(f, login(h.Label, h.Dir, h.Default), placed[h.Label]); missing {
			out = append(out, fd)
		}
	}
	return out
}

// Lines are, for the starts of one plan, each home's finding line through
// login, read once per home: "" where the runtime is signed in, or where
// there is no login to read with.
type Lines struct {
	login logins.Login
	read  map[string]contract.Finding
}

// NewLines reads through login.
func NewLines(login logins.Login) Lines {
	return Lines{login: login, read: map[string]contract.Finding{}}
}

// Of is h's line and its finding's id, both "" where it is signed in.
func (l Lines) Of(h logins.Home) (line, id string) {
	if l.login == nil {
		return "", ""
	}
	f, ok := l.read[h.Label]
	if !ok {
		f, _ = words.Of(l.login(h.Label, h.Dir, h.Default))
		l.read[h.Label] = f
	}
	if f.Check == "" {
		return "", ""
	}
	return f.Line(), f.ID()
}
