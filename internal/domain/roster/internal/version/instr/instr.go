// Package instr is the instruction part of a configuration version: each
// instruction file by its role, the level it is set at, and the digest of
// its contents. Its path is kept to show, never hashed, so a file moved to
// another path, or read on another machine, is the same part, and a changed
// byte is another.
package instr

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/birdtable/skein/internal/domain/roster/internal/version"
)

// Digest is the sha256 of an instruction file's contents, in hex.
func Digest(contents []byte) string {
	sum := sha256.Sum256(contents)
	return hex.EncodeToString(sum[:])
}

// Instruction is the file at path, of role, as a version's inputs hold it:
// its role as the level, the path to show, and the digest of contents.
func Instruction(role, path string, contents []byte) version.Instruction {
	return version.Instruction{Level: role, Path: path, Digest: Digest(contents)}
}

// Unread is the file at path, of role, that could not be read: its digest
// is "", never the digest of an empty file, so an unread file is never the
// part of one that was read empty.
func Unread(role, path string) version.Instruction {
	return version.Instruction{Level: role, Path: path}
}

// Part is in as a config_parts row holds it: the instruction kind, its role
// as both name and level, and its digest. The path is not in it.
func Part(in version.Instruction) version.Part {
	return version.Part{Kind: version.KindInstruction, Name: in.Level, Level: in.Level, Digest: in.Digest}
}
