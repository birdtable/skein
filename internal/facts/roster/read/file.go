package read

// File reads one config file into a spec.Doc: the size cap, and
// kernel/tomllines's parse of its bytes.
// Three readers each had their own copy of this (formation, config's tree,
// machine.toml's); File is the one the roster move ends in.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// MaxFile is the most of any one config file read: a person's file of a few
// dozen lines. It is config's cap, the number today.
const MaxFile = 1 << 20

// File reads the file at path as the config level level says it (machine,
// project, kind or agent) into a Doc.
//
// A file that is not there is Doc{Missing: true} and no error: whether that
// is a fault is the caller's, since a machine with no machine.toml is no
// fault. A file over MaxFile bytes is an error naming it, and a syntax error
// is an error that begins path:line, as formation's does.
//
// tomllines.Doc says how a table's entries are ordered and what line each value
// takes.
func File(path, level string) (spec.Doc, error) {
	doc := spec.Doc{Path: path, Level: level}
	src, err := readCapped(path)
	if errors.Is(err, fs.ErrNotExist) {
		doc.Missing = true
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	return tomllines.Doc(path, level, src)
}

// Parse is src, a config file's bytes, read as File reads the file at path:
// a syntax error begins path:line. The bytes are the caller's, so a file
// skein carries, a starter kind's, reads as one on disk does.
func Parse(path, level string, src []byte) (spec.Doc, error) {
	return tomllines.Doc(path, level, src)
}

// readCapped is the file's bytes, an error for more than MaxFile of them.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // a config file the caller named
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // read only
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > MaxFile {
		return nil, fmt.Errorf("%s: %d bytes, more than the %d a config file may hold", path, st.Size(), MaxFile)
	}
	// the file may have grown since the stat: read one byte past the cap
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, fmt.Errorf("%s: more than the %d bytes a config file may hold", path, MaxFile)
	}
	return b, nil
}
