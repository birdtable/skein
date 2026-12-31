// Package programs is where skein's three programs are found and what their
// files are called: skein, the Engine and the database program. A release
// puts the three in one folder, under one of two sets of names: the plain
// ones, as they are typed and packaged, or the ones a person is shown, as an
// app's folder holds them. Which set a folder holds is read from the folder,
// never from the system's name.
package programs

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Part is one of skein's programs, by its plain name.
type Part string

// The programs.
const (
	Skein    Part = names.Tool
	Engine   Part = spec.EngineProgram
	Database Part = spec.DatabaseProgram
)

// All is every program a release carries.
func All() []Part { return []Part{Skein, Engine, Database} }

// Shown is p's name as a person is shown it, and its file's in an app.
func (p Part) Shown() string {
	switch p {
	case Skein:
		return "Skein"
	case Engine:
		return "Skein Engine"
	case Database:
		return "Skein Database"
	}
	return string(p)
}

// Named is whether path, a program's file or its command line's first word,
// has one of the names of program, a plain name: another program has its own
// alone.
func Named(path, program string) bool {
	name := proc.LocalProgramName(path)
	return strings.EqualFold(name, program) || strings.EqualFold(name, Part(program).Shown())
}

// Beside is p in the folder of from, the full path of one of skein's
// programs. A link to from is followed first, so one in a PATH folder leads
// to the folder the release is in.
func Beside(from string, p Part) string {
	from = followed(from)
	dir := filepath.Dir(from)
	if isApp(dir) {
		return filepath.Join(dir, proc.LocalFileName(p.Shown()))
	}
	return filepath.Join(dir, proc.LocalFileName(string(p)))
}

// Real is path by the file it leads to, every link followed, and path as
// given where that can't be read. A program in an app is spelled as its file
// is: a disk that takes Skein and skein for one name starts it by either.
func Real(path string) string {
	to, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	if isApp(filepath.Dir(to)) {
		for _, p := range All() {
			if Named(to, string(p)) {
				return Beside(to, p)
			}
		}
	}
	return to
}

// Folder is the folder a release was unpacked in, by path, one of its
// programs: the one the program is in, and for a program in an app the one
// the app's own folder is in. The program need not be there any more.
func Folder(path string) string {
	dir := filepath.Dir(path)
	if app := filepath.Dir(filepath.Dir(dir)); filepath.Ext(app) == ".app" { // skein-app/<name>.app/Contents/MacOS
		return filepath.Dir(filepath.Dir(app))
	}
	return dir
}

// Typed is the plain name's file that starts p, one of skein's programs by
// its full path in an app: the link a release puts in the folder a person
// types skein from, beside the one the app is in. It is path itself where no
// such link leads to it. What is to outlive a release is written with it: the
// release before the app had its program there.
func Typed(path string, p Part) string {
	if !isApp(filepath.Dir(path)) {
		return path
	}
	link := filepath.Join(Folder(path), proc.LocalFileName(string(p)))
	if to, err := filepath.EvalSymlinks(link); err != nil || Real(to) != Real(path) {
		return path
	}
	return link
}

// isApp is whether dir holds the programs under the names a person is shown.
// It is told by the Engine's: a disk that takes Skein and skein for one name
// says nothing by skein's own.
func isApp(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, proc.LocalFileName(Engine.Shown())))
	return err == nil
}

// followed is the file path leads to where path is a link, else path as it
// is: a folder on the way that is a link stays as the caller wrote it.
func followed(path string) string {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return path
	}
	if to, err := filepath.EvalSymlinks(path); err == nil {
		return to
	}
	return path
}
