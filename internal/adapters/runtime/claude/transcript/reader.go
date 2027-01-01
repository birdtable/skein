package transcript

import (
	"os"

	"github.com/birdtable/go-files/fileid"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Reader is the spec.TranscriptReader the view and the report call, which
// cmd/skein hands in, and skein-engine's door. Rises, where it is not nil,
// is the memo its context reads keep between calls, which skein-engine
// gives it, so a round reads only what each transcript gained.
type Reader struct {
	Rises *Rises
}

var _ spec.TranscriptReader = Reader{}

// NewCache is a NewCache with store where there is one.
func (Reader) NewCache(store spec.TranscriptStore) spec.TranscriptCache {
	c := NewCache()
	if store != nil {
		c.WithStore(store)
	}
	return c
}

// NewFeed is the package's NewFeed.
func (Reader) NewFeed(store spec.TranscriptStore) spec.TranscriptFeed { return NewFeed(store) }

// ReadTail is the package's ReadTail.
func (Reader) ReadTail(path string, mode bool) (spec.TranscriptTail, error) {
	return ReadTail(path, mode)
}

// ReadReplies is the package's ReadReplies.
func (Reader) ReadReplies(path string, stop func(spec.TranscriptReading) bool) ([]spec.TranscriptReading, error) {
	return ReadReplies(path, stop)
}

// LastRefusal is the package's LastRefusal.
func (Reader) LastRefusal(path string) (spec.RefusedCall, bool, error) { return LastRefusal(path) }

// SentText is the package's SentText.
func (Reader) SentText(f *spec.TranscriptFile, s spec.TranscriptSent) (string, bool) {
	return SentText(f, s)
}

// ReceivedText is the package's ReceivedText.
func (Reader) ReceivedText(f *spec.TranscriptFile, r spec.TranscriptReceived) (string, bool) {
	return ReceivedText(f, r)
}

// Dir is the package's Dir.
func (Reader) Dir(home, cwd string) string { return Dir(home, cwd) }

// CheckpointVersion is the package's CheckpointVersion.
func (Reader) CheckpointVersion() int { return CheckpointVersion }

// MaxSteps is the package's MaxSteps.
func (Reader) MaxSteps() int { return MaxSteps }

// MaxMessages is the package's MaxMessages.
func (Reader) MaxMessages() int { return MaxMessages }

// List is the package's List.
func (Reader) List(dirs []string) (main, subs []spec.TranscriptEntry, err error) {
	return List(dirs)
}

// Stat is the file or folder at path, its time and size, by one stat.
func (Reader) Stat(path string) (spec.TranscriptEntry, error) {
	st, err := os.Stat(path)
	if err != nil {
		return spec.TranscriptEntry{}, err
	}
	return spec.TranscriptEntry{Path: path, Mod: st.ModTime(), Size: st.Size()}, nil
}

// Folders is the package's Folders.
func (Reader) Folders(homes []string, dir, transcript string) []string {
	return Folders(homes, dir, transcript)
}

// Mode is the package's Mode.
func (Reader) Mode(dirs []string, session string) (mode, unread string) { return Mode(dirs, session) }

// CleanupDays is the package's CleanupDays.
func (Reader) CleanupDays(home string) int { return CleanupDays(home) }

// FileID is the file at path as the store keys it, as the cache reads its
// own: the device and inode go-files reads from the open file, and its
// size.
func (Reader) FileID(path string) (transcriptfact.FileID, error) {
	return fileOf(path, func(k fileid.ID, _ *os.File, size int64) (transcriptfact.FileID, error) {
		return transcriptfact.FileID{Dev: k.Dev, Ino: k.Ino, Size: size}, nil
	})
}

// Identify is spec.TranscriptReader's: the file at path with its head digested.
func (Reader) Identify(path string) (transcriptfact.FileID, error) {
	return fileOf(path, func(k fileid.ID, f *os.File, size int64) (transcriptfact.FileID, error) {
		return transcriptfact.Identify(k.Dev, k.Ino, f, size)
	})
}

// fileOf is what id makes of the file at path, open, its key and its size.
func fileOf(path string, id func(fileid.ID, *os.File, int64) (transcriptfact.FileID, error)) (transcriptfact.FileID, error) {
	f, st, err := open(path)
	if err != nil {
		return transcriptfact.FileID{}, err
	}
	defer f.Close() //nolint:errcheck // read only
	k, err := fileid.Of(f)
	if err != nil {
		return transcriptfact.FileID{}, err
	}
	return id(k, f, st.Size())
}
