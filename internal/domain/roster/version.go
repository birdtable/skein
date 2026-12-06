package roster

// The configuration version's inputs and id, for the layers above the
// domain: the version package is internal to roster, so a start that builds
// its inputs reaches them here (#1782). Nothing in this file decides
// anything; each name is the version package's own.

import "github.com/birdtable/skein/internal/domain/roster/internal/version"

// Inputs are what a configuration version is built from.
type Inputs = version.Inputs

// Runtime is the runtime part of a version: its name and its version.
type Runtime = version.Runtime

// VersionID is the configuration version's id over in.
func VersionID(in Inputs) string { return version.ID(in) }

// Instruction is one instruction file of a version: its level, its path to
// show and the digest of its contents.
type Instruction = version.Instruction

// Part is one input of a version, as a config_parts row holds it.
type Part = version.Part

// Parts are in's parts, one or more of every kind.
func Parts(in Inputs) []Part { return version.Parts(in) }
